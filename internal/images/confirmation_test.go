package images

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

func TestConfirmationLifetime(t *testing.T) {
	var saved bool
	read := func() (bool, error) { return saved, nil }
	write := func(v bool) error { saved = v; return nil }
	start := func(want Confirmation) *Session {
		t.Helper()
		s := new(Session)
		if s.Confirmation() != AskEveryTime || s.loadConfirmation(read) != nil || s.Confirmation() != want {
			t.Fatalf("expected %d at launch", want)
		}
		return s
	}
	for _, next := range []Confirmation{SkipThisRun, AskEveryTime} {
		s := start(AskEveryTime)
		if err := s.setConfirmation(SkipThisRun, write); err != nil || s.Confirmation() != SkipThisRun {
			t.Fatal("temporary consent did not apply")
		}
		s = start(AskEveryTime)
		if err := s.setConfirmation(SkipAlways, write); err != nil || s.Confirmation() != SkipAlways {
			t.Fatal("persistent opt-in did not apply")
		}
		s = start(SkipAlways)
		if err := s.setConfirmation(next, write); err != nil || s.Confirmation() != next {
			t.Fatal("failed to revoke persistent opt-in")
		}
	}
	start(AskEveryTime)
}

func TestConfirmationFailureDefaultsToAsk(t *testing.T) {
	s := new(Session)
	failure := errors.New("test failure")
	if err := s.setConfirmation(99, func(bool) error {
		t.Fatal("invalid selection touched preferences")
		return nil
	}); err == nil || s.Confirmation() != AskEveryTime {
		t.Fatal("accepted invalid mode")
	}
	for _, mode := range []Confirmation{AskEveryTime, SkipThisRun, SkipAlways} {
		s.confirmation = SkipAlways
		if err := s.setConfirmation(mode, func(bool) error { return failure }); !errors.Is(err, failure) || s.Confirmation() != AskEveryTime {
			t.Fatal("failed write did not enforce confirmation")
		}
	}
	s.confirmation = SkipAlways
	if err := s.loadConfirmation(func() (bool, error) { return true, failure }); !errors.Is(err, failure) || s.Confirmation() != AskEveryTime {
		t.Fatal("failed read did not enforce confirmation")
	}
}

func TestDesktopConfirmationOnlyAffectsDesktopRequests(t *testing.T) {
	home := t.TempDir()
	for _, shared := range []bool{false, true} {
		for _, mode := range []Confirmation{AskEveryTime, SkipThisRun, SkipAlways} {
			s := new(Session)
			if err := s.setConfirmation(mode, func(bool) error { return nil }); err != nil {
				t.Fatal(err)
			}
			asked, sent := 0, 0
			g := testImageGenerator(home, mockTransport(func(*http.Request) (*http.Response, error) {
				sent++
				return response(403, "application/json", "{}"), nil
			}))
			g.confirm = func(context.Context, imageArgs) bool { asked++; return false }
			args := imageArgs{Prompt: "fixture"}
			s.Share(shared)
			if shared {
				g.credential = func() (string, error) {
					t.Fatal("unexpected access to independent credentials")
					return "", nil
				}
				if _, err := s.generate(t.Context(), g, args); err == nil || asked != 0 || sent != 0 {
					t.Fatal("desktop choice bypassed pending chat approval")
				}
				s.Begin(upstreamChatRequest(fakeImageToken))()
			}
			for range 2 {
				s.generate(t.Context(), g, args)
			}
			if mode == AskEveryTime {
				if asked != 2 || sent != 0 {
					t.Fatal("denied prompt must stop each call")
				}
			} else if asked != 0 || sent != 2 {
				t.Fatal("expected one simulated request per approved call")
			}
			if !shared {
				asked, sent = 0, 0
				g.generate(t.Context(), args)
				if asked != 1 || sent != 0 {
					t.Fatal("standalone generator lost confirmation")
				}
			}
		}
	}
}

func TestConfirmationCannotRetroactivelyApprovePendingPrompt(t *testing.T) {
	s := new(Session)
	g := testImageGenerator(t.TempDir(), mockTransport(func(*http.Request) (*http.Response, error) {
		t.Error("retroactively approved pending prompt")
		return nil, nil
	}))
	waiting, deny := make(chan struct{}), make(chan struct{})
	g.confirm = func(context.Context, imageArgs) bool {
		close(waiting)
		<-deny
		return false
	}
	result := make(chan error, 1)
	go func() {
		_, err := s.generate(t.Context(), g, imageArgs{Prompt: "fixture"})
		result <- err
	}()
	select {
	case <-waiting:
	case <-result:
		t.Fatal("missing confirmation")
	}
	err := s.setConfirmation(SkipThisRun, func(bool) error { return nil })
	close(deny)
	if reply := <-result; err != nil || reply == nil || s.Confirmation() != SkipThisRun {
		t.Fatal("preference should only apply to subsequent requests")
	}
}
