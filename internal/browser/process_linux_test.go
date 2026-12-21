package browser

import (
	"context"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestChromiumProcessExitsOnClose(t *testing.T) {
	exe := os.Getenv("FEATHERBROWSER_TEST_CHROMIUM")
	if exe == "" {
		t.Skip("requires sandbox-capable Chromium")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	s, err := Open(ctx, testNetwork(t, false, false), Options{Engine: "chromium", Headless: true, Executable: exe}, false, 45*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	p := chromedp.FromContext(s.chrome.ctx).Browser.Process()
	if p == nil {
		s.Close()
		t.Fatal("browser process unavailable")
	}
	pid := p.Pid
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, 0); err != syscall.ESRCH {
		t.Fatalf("browser process %d still exists or cannot be checked: %v", pid, err)
	}
}
