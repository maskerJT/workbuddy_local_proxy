package images

import "errors"

// Confirmation controls paid image requests handled by the desktop session.
// No remote caller can select a mode through MCP, HTTP or the local pipe.
type Confirmation uint8

const (
	AskEveryTime Confirmation = iota
	SkipThisRun
	SkipAlways
)

func (s *Session) Confirmation() Confirmation {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.confirmation
}

// LoadConfirmation restores only explicit persistent consent at desktop startup.
func (s *Session) LoadConfirmation() error {
	return s.loadConfirmation(userConfirmation.read)
}

func (s *Session) loadConfirmation(read func() (bool, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.confirmation = AskEveryTime
	always, err := read()
	if err == nil && always {
		s.confirmation = SkipAlways
	}
	return err
}

// SetConfirmation is called only by the desktop UI. Choosing either
// nonpersistent mode also revokes any previously saved opt-in.
func (s *Session) SetConfirmation(mode Confirmation) error {
	return s.setConfirmation(mode, userConfirmation.write)
}

func (s *Session) setConfirmation(mode Confirmation, write func(bool) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if mode > SkipAlways {
		return errors.New("无效的生图确认选项。")
	}
	if err := write(mode == SkipAlways); err != nil {
		// The previous stored choice may remain. The UI must warn the user.
		s.confirmation = AskEveryTime
		return err
	}
	s.confirmation = mode
	return nil
}
