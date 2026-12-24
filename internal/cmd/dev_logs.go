package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/ye-dev/multigravity-cli/internal/logbuf"
)

type devLogsAPIEnvelope struct {
	Success bool                 `json:"success"`
	Data    logbuf.QueryResponse `json:"data"`
	Error   string               `json:"error"`
}

func newDevLogsCmd() *cobra.Command {
	var (
		level   string
		source  string
		sinceID uint64
		limit   int
		apiURL  string
		token   string
		asJSON  bool
	)

	cmd := &cobra.Command{
		Use:   "dev-logs",
		Short: "Query the daemon sanitized error and log ring buffer",
		Long: `Query the bounded in-memory ring buffer exposed by 'multigravity serve'
(GET /api/v1/dev/logs). Contains sanitized HTTP 4xx/5xx errors, recovered panics,
telemetry warnings/errors, and forwarded desktop/web client errors.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			defer func() {
				level = ""
				source = ""
				sinceID = 0
				limit = logbuf.DefaultQueryLimit
				apiURL = ""
				token = ""
				asJSON = false
			}()

			baseURL := strings.TrimSpace(apiURL)
			if baseURL == "" {
				baseURL = strings.TrimSpace(os.Getenv("MULTIGRAVITY_API_URL"))
			}
			if baseURL == "" {
				baseURL = "http://127.0.0.1:8989"
			}
			baseURL = strings.TrimRight(baseURL, "/")

			authToken := strings.TrimSpace(token)
			if authToken == "" {
				authToken = strings.TrimSpace(os.Getenv("MULTIGRAVITY_API_TOKEN"))
			}

			endpoint, err := buildDevLogsURL(baseURL, level, source, sinceID, limit)
			if err != nil {
				return err
			}

			ctx, cancel := context.WithTimeout(cmd.Context(), 10*time.Second)
			defer cancel()

			req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
			if err != nil {
				return fmt.Errorf("failed to create dev-logs request: %w", err)
			}
			req.Header.Set("Accept", "application/json")
			if authToken != "" {
				req.Header.Set("Authorization", "Bearer "+authToken)
			}

			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return fmt.Errorf("failed to reach daemon at %s: %w", baseURL, err)
			}
			defer resp.Body.Close()

			body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
			if err != nil {
				return fmt.Errorf("failed to read dev-logs response: %w", err)
			}

			var env devLogsAPIEnvelope
			if err := json.Unmarshal(body, &env); err != nil {
				return fmt.Errorf("unexpected response from %s (HTTP %d): %w", endpoint, resp.StatusCode, err)
			}
			if resp.StatusCode >= 400 || !env.Success {
				msg := env.Error
				if msg == "" {
					msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
				}
				return fmt.Errorf("dev-logs query failed: %s", msg)
			}

			out := cmd.OutOrStdout()
			if asJSON {
				enc := json.NewEncoder(out)
				enc.SetIndent("", "  ")
				return enc.Encode(env.Data)
			}

			printDevLogs(out, env.Data)
			return nil
		},
	}

	cmd.Flags().StringVar(&level, "level", "", "Minimum severity level (trace, debug, info, warn, error)")
	cmd.Flags().StringVar(&source, "source", "", "Filter by source (server, web, desktop, tauri, cli, telemetry)")
	cmd.Flags().Uint64Var(&sinceID, "since-id", 0, "Return only entries with ID strictly greater than this cursor")
	cmd.Flags().IntVarP(&limit, "limit", "n", logbuf.DefaultQueryLimit, "Maximum number of recent entries to return (1-500)")
	cmd.Flags().StringVar(&apiURL, "url", "", "Daemon API base URL (default MULTIGRAVITY_API_URL or http://127.0.0.1:8989)")
	cmd.Flags().StringVar(&token, "token", "", "Bearer API token (default MULTIGRAVITY_API_TOKEN)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit structured JSON output")
	return cmd
}

func buildDevLogsURL(baseURL, level, source string, sinceID uint64, limit int) (string, error) {
	u, err := url.Parse(baseURL + "/api/v1/dev/logs")
	if err != nil {
		return "", fmt.Errorf("invalid --url %q: %w", baseURL, err)
	}
	q := u.Query()
	if v := strings.TrimSpace(level); v != "" {
		q.Set("level", v)
	}
	if v := strings.TrimSpace(source); v != "" {
		q.Set("source", v)
	}
	if sinceID > 0 {
		q.Set("since_id", strconv.FormatUint(sinceID, 10))
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func printDevLogs(out io.Writer, res logbuf.QueryResponse) {
	if len(res.Entries) == 0 {
		fmt.Fprintln(out, "No dev log entries matched.")
	} else {
		for _, e := range res.Entries {
			ts := time.UnixMilli(e.TSMS).Local().Format("15:04:05")
			lvl := strings.ToUpper(e.Level)
			target := e.Source
			if e.Target != "" {
				target += "/" + e.Target
			}
			line := fmt.Sprintf("[#%d] %s %-5s %s: %s", e.ID, ts, lvl, target, e.Message)
			if len(e.Fields) > 0 {
				keys := make([]string, 0, len(e.Fields))
				for k := range e.Fields {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				pairs := make([]string, 0, len(keys))
				for _, k := range keys {
					pairs = append(pairs, fmt.Sprintf("%s=%s", k, e.Fields[k]))
				}
				line += " {" + strings.Join(pairs, ", ") + "}"
			}
			fmt.Fprintln(out, line)
		}
	}
	fmt.Fprintf(out, "buffered=%d/%d dropped=%d latest_id=%d totals(error=%d warn=%d info=%d debug=%d trace=%d)\n",
		res.Buffered, res.Capacity, res.Dropped, res.LatestID,
		res.Totals.Error, res.Totals.Warn, res.Totals.Info, res.Totals.Debug, res.Totals.Trace)
}

var devLogsCmd = newDevLogsCmd()
