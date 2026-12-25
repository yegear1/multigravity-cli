package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"sync"
	"time"

	"github.com/ye-dev/multigravity-cli/internal/agent"
	"github.com/ye-dev/multigravity-cli/internal/deck"
	"github.com/ye-dev/multigravity-cli/internal/gateway"
	"github.com/ye-dev/multigravity-cli/internal/logbuf"
	"github.com/ye-dev/multigravity-cli/internal/mcp"
	"github.com/ye-dev/multigravity-cli/internal/profile"
	"github.com/ye-dev/multigravity-cli/internal/quota"
	"github.com/ye-dev/multigravity-cli/internal/swarm"
)

// Config defines the configuration parameters for the HTTP server
type Config struct {
	Host               string
	Port               int
	Version            string
	StartTime          time.Time
	AuthToken          string
	AllowEphemeralPort bool
	QuotaPollInterval  time.Duration
	DeckStorePath      string
	LogBuffer          *logbuf.Buffer
	LogDir             string
}

type hubProcess struct {
	profile   string
	url       string
	embedURL  string
	port      int
	embedPort int
	pid       int
	cwd       string
	startedAt time.Time
	cmd       *exec.Cmd
	embedSrv  *http.Server
	done      chan struct{}
}

// Server encapsulates the HTTP server instance and router
type Server struct {
	mu          sync.Mutex
	cfg         Config
	ctx         context.Context
	cancel      context.CancelFunc
	httpServer  *http.Server
	mux         *http.ServeMux
	listener    net.Listener
	broker      *Broker
	gateway     *gateway.Gateway
	mcpServer   *mcp.Server
	mcpHandler  *mcp.HTTPHandler
	quotaPoller *quota.QuotaPoller
	deckStore   *deck.Store
	logBuffer   *logbuf.Buffer
	logLimiter  *ipRateLimiter
	patterns    []string

	authMu        sync.Mutex
	pendingLogins map[string]*pendingAuthEntry

	hubMu sync.Mutex
	hubs  map[string]*hubProcess

	swarmMu         sync.Mutex
	swarmSchedulers map[string]*swarm.Scheduler
}

// NewServer creates a new HTTP server instance with configured routes
func NewServer(cfg Config) *Server {
	if cfg.Host == "" {
		cfg.Host = "127.0.0.1"
	}
	if cfg.Port < 0 {
		if cfg.AllowEphemeralPort {
			cfg.Port = 0
		} else {
			cfg.Port = 8989
		}
	} else if cfg.Port == 0 && !cfg.AllowEphemeralPort {
		cfg.Port = 8989
	}
	if cfg.StartTime.IsZero() {
		cfg.StartTime = time.Now()
	}
	if cfg.QuotaPollInterval <= 0 {
		cfg.QuotaPollInterval = 10 * time.Second
	}

	gw := gateway.NewGateway(
		gateway.WithTokenResolver(resolveProfileAccessToken),
		gateway.WithQuotaRefresh(refreshProfileQuota),
	)
	if profs, err := profile.ListProfiles(); err == nil && len(profs) > 0 {
		gw.Router().SyncProfiles(profs)
	}

	logBuffer := cfg.LogBuffer
	if logBuffer == nil {
		logBuffer = logbuf.New()
	}

	mcpSrv := mcp.NewDefaultServer()
	mcpSrv.SetLogBuffer(logBuffer)
	mcpH := mcp.NewHTTPHandler(mcpSrv)

	deckStore := deck.DefaultStore()
	if cfg.DeckStorePath != "" {
		deckStore = deck.NewStore(cfg.DeckStorePath)
	}

	srvCtx, srvCancel := context.WithCancel(context.Background())
	poller := quota.NewQuotaPoller(cfg.QuotaPollInterval)

	s := &Server{
		cfg:           cfg,
		ctx:           srvCtx,
		cancel:        srvCancel,
		mux:           http.NewServeMux(),
		broker:        NewBroker(),
		gateway:       gw,
		mcpServer:     mcpSrv,
		mcpHandler:    mcpH,
		quotaPoller:   poller,
		deckStore:     deckStore,
		logBuffer:     logBuffer,
		logLimiter:    newIPRateLimiter(logRateLimitMax, logRateLimitWin),
		pendingLogins: make(map[string]*pendingAuthEntry),
		hubs:          make(map[string]*hubProcess),
	}

	poller.SetOnChange(func(snap quota.FleetQuotaSnapshot) {
		s.broker.Broadcast(SSEEvent{
			Event: "quota",
			Data:  snap,
		})
	})
	poller.Start(srvCtx)

	agent.GetDefaultManager().SetOnStateChange(func(sess agent.Session) {
		s.broker.Broadcast(SSEEvent{
			Event: "agent_state",
			Data:  sess,
		})
	})

	s.broker.Start(2 * time.Second)
	s.setupRoutes()
	return s
}

// Handler returns the HTTP handler with middleware
func (s *Server) Handler() http.Handler {
	return s.errorCaptureMiddleware(s.corsMiddleware(s.authMiddleware(s.mux)))
}

// Addr returns the configured or active listener address
func (s *Server) Addr() string {
	s.mu.Lock()
	ln := s.listener
	s.mu.Unlock()
	if ln != nil {
		return ln.Addr().String()
	}
	return fmt.Sprintf("%s:%d", s.cfg.Host, s.cfg.Port)
}

// Listen binds the TCP socket and prepares the HTTP server without blocking.
func (s *Server) Listen() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener != nil {
		return nil
	}
	addr := fmt.Sprintf("%s:%d", s.cfg.Host, s.cfg.Port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("failed to bind to %s: %w", addr, err)
	}
	s.listener = ln
	s.httpServer = &http.Server{
		Addr:              ln.Addr().String(),
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	return nil
}

// Serve accepts connections on the bound listener (blocking). Calls Listen if not yet bound.
func (s *Server) Serve() error {
	if err := s.Listen(); err != nil {
		return err
	}
	s.mu.Lock()
	ln := s.listener
	hs := s.httpServer
	s.mu.Unlock()

	if err := hs.Serve(ln); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

// Start binds the socket and starts serving requests (blocking)
func (s *Server) Start() error {
	return s.Serve()
}

// Broker returns the active SSE event broker
func (s *Server) Broker() *Broker {
	return s.broker
}

// Gateway returns the OpenAI-compatible completions gateway
func (s *Server) Gateway() *gateway.Gateway {
	return s.gateway
}

// SetGateway overrides the gateway instance (primarily for testing)
func (s *Server) SetGateway(gw *gateway.Gateway) {
	s.gateway = gw
}

// QuotaPoller returns the background fleet quota poller.
func (s *Server) QuotaPoller() *quota.QuotaPoller {
	return s.quotaPoller
}

// DeckStore returns the workspace deck store.
func (s *Server) DeckStore() *deck.Store {
	return s.deckStore
}

// MCPServer returns the native MCP server instance
func (s *Server) MCPServer() *mcp.Server {
	return s.mcpServer
}

// LogBuffer returns the bounded diagnostic error/log ring buffer for this server.
func (s *Server) LogBuffer() *logbuf.Buffer {
	return s.logBuffer
}

// Shutdown initiates graceful termination of the HTTP server
func (s *Server) Shutdown(ctx context.Context) error {
	if s.cancel != nil {
		s.cancel()
	}
	s.cancelPendingLogins()
	s.stopAllHubs()
	if s.quotaPoller != nil {
		s.quotaPoller.Stop()
	}
	if s.broker != nil {
		s.broker.Stop()
	}
	s.mu.Lock()
	hs := s.httpServer
	s.mu.Unlock()
	if hs == nil {
		return nil
	}
	return hs.Shutdown(ctx)
}
