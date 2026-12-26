package deskwork

// AllowEveryRole makes the service a host that lets every role do everything.
func (s *Service) AllowEveryRole() { s.anyRole = true }
