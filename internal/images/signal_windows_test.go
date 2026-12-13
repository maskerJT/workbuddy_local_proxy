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
