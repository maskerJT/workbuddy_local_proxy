package images

import "testing"

func TestImageSignalLifetime(t *testing.T) {
	// An out-of-range port isolates these kernel objects from actual clients.
	const port = 65536
	if Connected(port) {
		t.Fatal("query created an event or found a stale handle")
	}
	first, second := signalConnected(port), signalConnected(port)
	if first == nil || second == nil {
		t.Fatal("could not create both event handles")
	}
	both := Connected(port)
	other := Connected(port + 1)
	first()
	one := Connected(port)
	second()
	if !both || !one || other || Connected(port) {
		t.Fatal("signal must track all live sessions on exactly one port")
	}
}

func TestOfflineCheckHasNoSignal(t *testing.T) {
	if !SelfCheck() || Connected(0) {
		t.Fatal("the offline self-check must not leave a live session")
	}
}

func TestShortHandshakeBetweenDesktopPolls(t *testing.T) {
	const port = 65539
	w := WatchHandshakes(port)
	other := WatchHandshakes(port + 1)
	defer other.Close()
	if w.Seen() || Connected(port) {
		t.Fatal("watching cannot create a session")
	}
	stop := signalConnected(port)
	if stop == nil {
		t.Fatal("signal failed")
	}
	stop() // the stdio process is already gone at the first UI poll
	seen := w.Seen() && w.Seen()
	w.Close()
	reopened := WatchHandshakes(port)
	defer reopened.Close()
	if !seen || other.Seen() || Connected(port) || reopened.Seen() {
		t.Fatal("a completed handshake must last only for this app run and port")
	}
}
