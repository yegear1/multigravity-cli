package logbuf

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
)

// SlogHandler mirrors slog records at or above minLevel into a bounded Buffer while
// forwarding every record to the wrapped downstream handler.
type SlogHandler struct {
	next     slog.Handler
	buf      *Buffer
	source   string
	minLevel slog.Level
	attrs    []slog.Attr
	groups   []string
}

// NewSlogHandler creates a slog.Handler tee forwarding records >= minLevel to buf.
// If buf is nil, Default() is used. If source is empty, "server" is used.
func NewSlogHandler(next slog.Handler, buf *Buffer, source string, minLevel slog.Level) *SlogHandler {
	if buf == nil {
		buf = Default()
	}
	if strings.TrimSpace(source) == "" {
		source = "server"
	}
	return &SlogHandler{
		next:     next,
		buf:      buf,
		source:   source,
		minLevel: minLevel,
	}
}

func (h *SlogHandler) Enabled(ctx context.Context, level slog.Level) bool {
	if level >= h.minLevel {
		return true
	}
	if h.next != nil {
		return h.next.Enabled(ctx, level)
	}
	return false
}

func (h *SlogHandler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= h.minLevel && h.buf != nil {
		fields := make(map[string]string)
		target := "slog"
		traceID := ""

		collect := func(prefix string, a slog.Attr) {
			a.Value = a.Value.Resolve()
			if a.Equal(slog.Attr{}) {
				return
			}
			key := a.Key
			if prefix != "" {
				key = prefix + "." + key
			}
			if a.Value.Kind() == slog.KindGroup {
				for _, child := range a.Value.Group() {
					val := fmt.Sprintf("%v", child.Value.Resolve().Any())
					ck := child.Key
					if key != "" {
						ck = key + "." + ck
					}
					fields[ck] = val
				}
				return
			}
			val := fmt.Sprintf("%v", a.Value.Any())
			switch strings.ToLower(a.Key) {
			case "target", "component", "subsystem":
				if val != "" {
					target = val
				}
			case "trace_id", "request_id":
				if traceID == "" && val != "" {
					traceID = val
				}
				fields[key] = val
			default:
				fields[key] = val
			}
		}

		prefix := strings.Join(h.groups, ".")
		for _, a := range h.attrs {
			collect(prefix, a)
		}
		r.Attrs(func(a slog.Attr) bool {
			collect(prefix, a)
			return true
		})

		h.buf.PushWithTrace(h.source, slogLevelString(r.Level), target, traceID, r.Message, fields)
	}

	if h.next != nil && h.next.Enabled(ctx, r.Level) {
		return h.next.Handle(ctx, r)
	}
	return nil
}

func (h *SlogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	cp := *h
	if h.next != nil {
		cp.next = h.next.WithAttrs(attrs)
	}
	cp.attrs = append(append([]slog.Attr(nil), h.attrs...), attrs...)
	return &cp
}

func (h *SlogHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	cp := *h
	if h.next != nil {
		cp.next = h.next.WithGroup(name)
	}
	cp.groups = append(append([]string(nil), h.groups...), name)
	return &cp
}

func slogLevelString(l slog.Level) string {
	switch {
	case l >= slog.LevelError:
		return "error"
	case l >= slog.LevelWarn:
		return "warn"
	case l >= slog.LevelInfo:
		return "info"
	default:
		return "debug"
	}
}
