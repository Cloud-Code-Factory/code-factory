package state

// GuideSeen says whether the getting-started guide has been seen (its Go to the console clicked): the page shows it
// by itself only until then.
func (s *Store) GuideSeen() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.f.GuideSeen
}

// SetGuideSeen marks the getting-started guide seen and saves the file.
func (s *Store) SetGuideSeen() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f.GuideSeen {
		return nil
	}
	s.f.GuideSeen = true
	return s.save()
}

// LoginItemAsked says whether you were asked about Open at login: by the menu bar's one-time question, or by the
// setup wizard's Finish setup. Once asked, never again, whatever the answer.
func (s *Store) LoginItemAsked() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.f.LoginItemAsked
}

// SetLoginItemAsked records that you were asked about Open at login and saves the file.
func (s *Store) SetLoginItemAsked() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f.LoginItemAsked {
		return nil
	}
	s.f.LoginItemAsked = true
	return s.save()
}
