package session

func (s *Service) CreateReplacementContinuationPinned(previous Continuation) (Continuation, error) {
	return s.createContinuation(previous.SessionID, CreateContinuationRequest{
		RuntimeProfileID: previous.RuntimeProfileID, RuntimeProvider: previous.RuntimeProvider, Runner: previous.Runner,
		RuntimeConfigID: previous.RuntimeConfigID, ContainerID: previous.ContainerID,
		NativeSessionID: previous.NativeSessionID, NativeSessionPath: previous.NativeSessionPath,
	}, true, nil)
}
