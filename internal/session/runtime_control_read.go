package session

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

func (s *Service) LatestRuntimeConfig(sessionID string) (*RuntimeConfigVersion, error) {
	return scanRuntimeConfigVersion(s.db.QueryRow(`SELECT id,session_id,version,runtime_profile_id,config_json,created_at FROM session_runtime_config_versions WHERE session_id=? ORDER BY version DESC LIMIT 1`, sessionID), "latest")
}

func (s *Service) RuntimeConfigVersion(sessionID, versionID string) (*RuntimeConfigVersion, error) {
	return scanRuntimeConfigVersion(s.db.QueryRow(`SELECT id,session_id,version,runtime_profile_id,config_json,created_at FROM session_runtime_config_versions WHERE session_id=? AND id=?`, sessionID, versionID), "pinned")
}

func scanRuntimeConfigVersion(row *sql.Row, label string) (*RuntimeConfigVersion, error) {
	var version RuntimeConfigVersion
	var configJSON, createdAt string
	err := row.Scan(&version.ID, &version.SessionID, &version.Version, &version.RuntimeProfileID, &configJSON, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s Session Runtime configuration: %w", label, err)
	}
	if err := json.Unmarshal([]byte(configJSON), &version.Config); err != nil {
		return nil, fmt.Errorf("decode %s Session Runtime configuration: %w", label, err)
	}
	version.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return nil, fmt.Errorf("parse %s Session Runtime configuration time: %w", label, err)
	}
	return &version, nil
}

func (s *Service) LatestAppliedTurnSelectionEvent(sessionID string) (*Event, error) {
	const whitespace = "\t\n\v\f\r \u0085\u00a0\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u2028\u2029\u202f\u205f\u3000"
	rows, err := s.db.Query(`WITH candidates AS (
 SELECT *,
 CASE WHEN json_type(payload_json,'$.model_provider_id')='text' THEN json_extract(payload_json,'$.model_provider_id') ELSE '' END AS provider,
 CASE WHEN json_type(payload_json,'$.model')='text' THEN json_extract(payload_json,'$.model') ELSE '' END AS model,
 COALESCE(NULLIF(CASE WHEN json_type(payload_json,'$.requested_reasoning_effort')='text' THEN json_extract(payload_json,'$.requested_reasoning_effort') ELSE '' END,''), CASE WHEN json_type(payload_json,'$.reasoning_effort')='text' THEN json_extract(payload_json,'$.reasoning_effort') ELSE '' END) AS effort
 FROM session_events WHERE session_id=? AND kind IN ('conversation','turn'))
 SELECT id,session_id,seq,kind,payload_json,created_at FROM candidates
 WHERE (trim(provider,?)!='' OR trim(model,?)!='' OR trim(effort,?)!='') AND COALESCE(json_extract(payload_json,'$.outcome'),'')='applied' ORDER BY seq DESC LIMIT 1`, sessionID, whitespace, whitespace, whitespace)
	if err != nil {
		return nil, fmt.Errorf("read latest applied Session Runtime Turn Selection: %w", err)
	}
	defer rows.Close()
	events, err := scanEvents(rows)
	if err != nil {
		return nil, err
	}
	if len(events) == 0 {
		return nil, nil
	}
	return &events[0], nil
}
