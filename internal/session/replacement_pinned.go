package session

import "database/sql"

func (s *Service) CreateReplacementContinuationPinned(previous Continuation) (Continuation, error) {
	return s.createContinuation(previous.SessionID, CreateContinuationRequest{
		RuntimeProfileID: previous.RuntimeProfileID, RuntimeProvider: previous.RuntimeProvider, Runner: previous.Runner,
		RuntimeConfigID: previous.RuntimeConfigID, ContainerID: previous.ContainerID,
		NativeSessionID: previous.NativeSessionID, NativeSessionPath: previous.NativeSessionPath,
	}, true, nil)
}

func (s *Service) RecordReplacementConfigTx(tx *sql.Tx, replacement Continuation, config map[string]any) error {
	version, err := s.RecordRuntimeConfigTx(tx, replacement.SessionID, replacement.RuntimeProfileID, config)
	if err != nil {
		return err
	}
	result, err := tx.Exec(`UPDATE session_continuations SET runtime_config_version_id=?
		WHERE session_id=? AND id=? AND runtime_config_version_id=?`, version.ID, replacement.SessionID, replacement.ID, replacement.RuntimeConfigID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrContinuationStatusConflict
	}
	return nil
}
