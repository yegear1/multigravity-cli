package logbuf

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

func TestEvictsOldestAndTracksDroppedAndTotals(t *testing.T) {
	buf := NewWithCapacity(3)
	id1 := buf.Push("server", "info", "a", "one", nil)
	id2 := buf.Push("server", "warn", "b", "two", nil)
	id3 := buf.Push("web", "error", "c", "three", nil)
	id4 := buf.Push("server", "error", "d", "four", nil)

	if id1 != 1 || id2 != 2 || id3 != 3 || id4 != 4 {
		t.Fatalf("unexpected IDs: %d %d %d %d", id1, id2, id3, id4)
	}

	all := buf.Query(Query{})
	if all.Buffered != 3 || all.Capacity != 3 || all.Dropped != 1 || all.LatestID != 4 {
		t.Fatalf("unexpected metadata: %+v", all)
	}
	if len(all.Entries) != 3 || all.Entries[0].ID != 2 || all.Entries[1].ID != 3 || all.Entries[2].ID != 4 {
		t.Fatalf("unexpected entries: %+v", all.Entries)
	}
	wantTotals := Counts{Error: 2, Warn: 1, Info: 1}
	if all.Totals != wantTotals {
		t.Fatalf("totals = %+v, want %+v", all.Totals, wantTotals)
	}
}

func TestFiltersByLevelSourceSinceIDAndLimit(t *testing.T) {
	buf := NewWithCapacity(10)
	buf.Push("server", "debug", "t", "d1", nil)
	buf.Push("server", "info", "t", "i1", nil)
	buf.Push("server", "warn", "t", "w1", nil)
	buf.Push("web", "error", "w", "e1", nil)
	buf.Push("server", "error", "t", "e2", nil)

	warnsUp := buf.Query(Query{Level: "warn"})
	if len(warnsUp.Entries) != 3 || warnsUp.Entries[0].Message != "w1" || warnsUp.Entries[2].Message != "e2" {
		t.Fatalf("unexpected warnsUp: %+v", warnsUp.Entries)
	}

	webOnly := buf.Query(Query{Source: "client"})
	if len(webOnly.Entries) != 1 || webOnly.Entries[0].Message != "e1" || webOnly.Entries[0].Source != "web" {
		t.Fatalf("unexpected webOnly: %+v", webOnly.Entries)
	}

	inc := buf.Query(Query{SinceID: 3})
	if len(inc.Entries) != 2 || inc.Entries[0].ID != 4 || inc.Entries[1].ID != 5 {
		t.Fatalf("unexpected incremental: %+v", inc.Entries)
	}

	limited := buf.Query(Query{Limit: 2})
	if len(limited.Entries) != 2 || limited.Entries[0].ID != 4 || limited.Entries[1].ID != 5 {
		t.Fatalf("unexpected limited: %+v", limited.Entries)
	}
}

func TestRedactsSensitiveFieldsAndInlineSecrets(t *testing.T) {
	buf := NewWithCapacity(5)
	buf.Push("server", "warn", "auth",
		"failed Authorization: Bearer abc.def.ghi&ticket=xyz123 --csrf_token=tok9 --host_bridge_token br8 monkey=ok",
		map[string]string{
			"access_token": "super-secret-value",
			"room":         "sala-1",
		},
	)

	entry := buf.Query(Query{}).Entries[0]
	if entry.Fields["access_token"] != "[redacted]" {
		t.Fatalf("expected access_token redacted, got %q", entry.Fields["access_token"])
	}
	if entry.Fields["room"] != "sala-1" {
		t.Fatalf("expected room preserved, got %q", entry.Fields["room"])
	}
	for _, secret := range []string{"abc.def.ghi", "xyz123", "tok9", "br8"} {
		if strings.Contains(entry.Message, secret) {
			t.Fatalf("message leaked secret %q: %s", secret, entry.Message)
		}
	}
	for _, want := range []string{"Bearer [redacted]", "ticket=[redacted]", "--csrf_token=[redacted]", "--host_bridge_token [redacted]", "monkey=ok"} {
		if !strings.Contains(entry.Message, want) {
			t.Fatalf("message missing %q: %s", want, entry.Message)
		}
	}
}

func TestClippingAndControlCharSanitization(t *testing.T) {
	buf := NewWithCapacity(5)
	longMsg := strings.Repeat("é", maxMessageChars+25) + "\x00\r\ntail"
	fields := make(map[string]string, maxFields+4)
	for i := 0; i < maxFields+4; i++ {
		fields[fmt.Sprintf("f%02d", i)] = "v"
	}
	buf.Push("desktop", "unknown", "target\x07name", longMsg, fields)

	entry := buf.Query(Query{}).Entries[0]
	if entry.Level != "info" {
		t.Fatalf("expected unknown level normalized to info, got %q", entry.Level)
	}
	if entry.Source != "desktop" {
		t.Fatalf("expected desktop source, got %q", entry.Source)
	}
	if strings.ContainsRune(entry.Target, '\x07') {
		t.Fatalf("target kept control char: %q", entry.Target)
	}
	if !utf8.ValidString(entry.Message) || utf8.RuneCountInString(entry.Message) > maxMessageChars {
		t.Fatalf("invalid clipped message: len=%d valid=%v", utf8.RuneCountInString(entry.Message), utf8.ValidString(entry.Message))
	}
	if len(entry.Fields) != maxFields {
		t.Fatalf("expected %d fields, got %d", maxFields, len(entry.Fields))
	}
}

func TestNormalizeClientLevelDefaultsToError(t *testing.T) {
	if got := NormalizeClientLevel(""); got != "error" {
		t.Fatalf("empty = %q, want error", got)
	}
	if got := NormalizeClientLevel("warning"); got != "warn" {
		t.Fatalf("warning = %q, want warn", got)
	}
	if got := NormalizeClientLevel("weird"); got != "error" {
		t.Fatalf("weird = %q, want error", got)
	}
}

func TestConcurrentPushAndQuery(t *testing.T) {
	buf := NewWithCapacity(50)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				buf.Push("server", "error", "t", fmt.Sprintf("g%d-%d", id, i), map[string]string{"i": fmt.Sprintf("%d", i)})
				_ = buf.Query(Query{Limit: 10})
			}
		}(g)
	}
	wg.Wait()
	res := buf.Query(Query{Limit: 500})
	if res.Buffered != 50 || res.Totals.Error != 320 || res.Dropped != 270 {
		t.Fatalf("unexpected concurrent stats: %+v", res)
	}
}

func TestDedupConsecutiveIdenticalEntries(t *testing.T) {
	buf := NewWithCapacity(5)
	id1 := buf.PushWithTrace("desktop", "error", "sse", "req-1", "connection lost", map[string]string{"code": "503"})
	id2 := buf.PushWithTrace("desktop", "error", "sse", "req-1", "connection lost", map[string]string{"code": "503"})
	id3 := buf.PushWithTrace("desktop", "error", "sse", "req-1", "connection lost", map[string]string{"code": "503"})

	if id1 != 1 || id2 != 2 || id3 != 3 {
		t.Fatalf("expected monotonic IDs 1,2,3 got %d,%d,%d", id1, id2, id3)
	}
	res := buf.Query(Query{SinceID: 1})
	if res.Buffered != 1 || res.Totals.Error != 3 || res.LatestID != 3 {
		t.Fatalf("unexpected dedup metadata: %+v", res)
	}
	if len(res.Entries) != 1 || res.Entries[0].RepeatCount != 3 || res.Entries[0].ID != 3 {
		t.Fatalf("unexpected dedup entry: %+v", res.Entries)
	}
}

func TestErrorWarnProtectedFromInfoFloodEviction(t *testing.T) {
	buf := NewWithCapacity(4)
	buf.Push("server", "error", "db", "root cause error", nil)
	buf.Push("server", "warn", "http", "important warn", nil)
	for i := 0; i < 20; i++ {
		buf.Push("server", "info", "poll", fmt.Sprintf("heartbeat-%d", i), nil)
	}

	res := buf.Query(Query{Level: "warn"})
	if len(res.Entries) != 2 {
		t.Fatalf("expected both error and warn preserved, got %d: %+v", len(res.Entries), res.Entries)
	}
	if res.Entries[0].Message != "root cause error" || res.Entries[1].Message != "important warn" {
		t.Fatalf("unexpected preserved entries: %+v", res.Entries)
	}
}

func TestLowSeverityDroppedWhenBufferFullOfErrors(t *testing.T) {
	buf := NewWithCapacity(2)
	buf.Push("server", "error", "a", "err-1", nil)
	buf.Push("server", "warn", "b", "warn-1", nil)
	buf.Push("server", "info", "c", "info-noise", nil)

	res := buf.Query(Query{})
	if res.Buffered != 2 || res.Dropped != 1 || res.Totals.Info != 1 {
		t.Fatalf("unexpected stats: %+v", res)
	}
	if res.Entries[0].Message != "err-1" || res.Entries[1].Message != "warn-1" {
		t.Fatalf("error/warn evicted by info: %+v", res.Entries)
	}
}

func TestTraceIDFilterAndFormatMarkdown(t *testing.T) {
	buf := NewWithCapacity(10)
	buf.PushWithTrace("server", "error", "http", "req-42", "boom", map[string]string{"status": "500"})
	buf.PushWithTrace("server", "error", "http", "req-99", "other", nil)

	res := buf.Query(Query{TraceID: "req-42"})
	if len(res.Entries) != 1 || res.Entries[0].TraceID != "req-42" {
		t.Fatalf("unexpected trace filter result: %+v", res.Entries)
	}
	res.PreviousCrash = &CrashTail{File: "servidor-anterior.log", Lines: 1, Content: "fatal: panic"}
	md := FormatMarkdown(res)
	for _, want := range []string{"# Dev Logs", "trace=req-42", "**ERROR**", "boom", "## Previous Crash Log", "fatal: panic"} {
		if !strings.Contains(md, want) {
			t.Fatalf("markdown missing %q:\n%s", want, md)
		}
	}
}

func TestSlogHandlerMirrorsWarnAndErrorWithRedaction(t *testing.T) {
	buf := NewWithCapacity(10)
	logger := slog.New(NewSlogHandler(slog.DiscardHandler, buf, "server", slog.LevelWarn))
	logger.Info("ignored info")
	logger.With("component", "poller", "trace_id", "tr-7").Warn("quota slow", "api_key", "supersecret", "profile", "p1")
	logger.Error("failed Bearer secret999")

	res := buf.Query(Query{})
	if len(res.Entries) != 2 {
		t.Fatalf("expected 2 mirrored slog entries, got %d: %+v", len(res.Entries), res.Entries)
	}
	e0 := res.Entries[0]
	if e0.Target != "poller" || e0.TraceID != "tr-7" || e0.Fields["api_key"] != "[redacted]" || e0.Fields["profile"] != "p1" {
		t.Fatalf("unexpected first slog entry: %+v", e0)
	}
	if strings.Contains(res.Entries[1].Message, "secret999") {
		t.Fatalf("slog message leaked secret: %+v", res.Entries[1])
	}
}

func TestReadPreviousCrashRedactsAndPrefersAnterior(t *testing.T) {
	dir := t.TempDir()
	logsDir := filepath.Join(dir, "logs")
	if err := os.MkdirAll(logsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logsDir, "servidor.log"), []byte("current run\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logsDir, "servidor-anterior.log"), []byte("line1\npanic token=leak123\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tail := ReadPreviousCrash(dir, 10, 4096)
	if tail == nil || tail.File != "servidor-anterior.log" || tail.Lines != 2 {
		t.Fatalf("unexpected crash tail: %+v", tail)
	}
	if strings.Contains(tail.Content, "leak123") || !strings.Contains(tail.Content, "token=[redacted]") {
		t.Fatalf("crash tail failed redaction: %+v", tail)
	}
}
