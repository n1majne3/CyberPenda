package traffic

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

func EvidenceSnapshotFor(exchange Exchange) EvidenceSnapshot {
	return EvidenceSnapshot{
		Schema: EvidenceSnapshotSchema, ExchangeID: exchange.ID, ProjectID: exchange.ProjectID, OwnerKind: exchange.OwnerKind,
		TaskID: exchange.TaskID, SessionID: exchange.SessionID, ContinuationID: exchange.ContinuationID, ActorID: exchange.ActorID,
		Method: exchange.Method, URL: exchange.URL, RequestHeaders: exchange.RequestHeaders, RequestBody: exchange.RequestBody,
		RequestBodyTruncated: exchange.RequestBodyTruncated, ResponseStatus: exchange.ResponseStatus, ResponseHeaders: exchange.ResponseHeaders,
		ResponseBody: exchange.ResponseBody, ResponseBodyTruncated: exchange.ResponseBodyTruncated, StartedAt: stampTime(exchange.StartedAt),
		DurationMS: exchange.DurationMS, AssetID: exchange.AssetID, Error: exchange.Error, MaskedFields: exchange.MaskedFields,
		Masker: exchange.Masker, RecordedAt: stampTime(exchange.CreatedAt),
	}
}

func RenderEvidenceSnapshot(exchange Exchange) (snapshot string, digest string, size int64, err error) {
	raw, err := json.Marshal(EvidenceSnapshotFor(exchange))
	if err != nil {
		return "", "", 0, err
	}
	sum := sha256.Sum256(raw)
	return string(raw), hex.EncodeToString(sum[:]), int64(len(raw)), nil
}
