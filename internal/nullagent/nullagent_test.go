package nullagent

import (
	"os"
	"path/filepath"
	"testing"

	"automagik.si/lmark/internal/session"
)

func TestNullAgentWritesTheMessageByteExact(t *testing.T) {
	dir := t.TempDir()
	msg := "line one\n\n  line \"two\" <tag> & tab\there\n"
	if rc := Main([]string{"--profile", "bench", "--session-dir", dir, msg}); rc != 0 {
		t.Fatalf("exit %d", rc)
	}
	got, err := os.ReadFile(filepath.Join(dir, "received-message.txt"))
	if err != nil || string(got) != msg {
		t.Fatalf("received-message.txt = %q, %v", got, err)
	}
	f := session.Find(dir)
	text, _, ok := session.FirstUserMessage(f.Main)
	if !ok || text != msg {
		t.Fatalf("session first user message = %q ok=%v", text, ok)
	}
}
