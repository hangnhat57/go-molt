package gateway

// Channels returns the channel manager (needed for external registration)
func (s *Server) Channels() *ChannelManager {
	return s.channels
}

// Sessions returns the session manager
func (s *Server) Sessions() *SessionManager {
	return s.sessions
}
