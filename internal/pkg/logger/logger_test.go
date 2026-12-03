package logger

import "testing"

func TestNewJSONAndConsole(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"json", "console"} {
		log, err := New("debug", format)
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		log.Info("ok")
		_ = log.Sync()
	}
	if _, err := New("nope", "json"); err == nil {
		t.Fatal("expected bad level error")
	}
	if _, err := New("info", "xml"); err == nil {
		t.Fatal("expected bad format error")
	}
}
