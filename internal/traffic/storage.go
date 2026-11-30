package traffic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type rowScanner interface {
	Scan(...any) error
}

type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

const exchangeColumns = `id,project_id,owner_kind,task_id,session_id,continuation_id,actor_id,method,url,scheme,host,port,path,query,request_headers_json,request_body,request_body_truncated,request_body_bytes,response_status,response_headers_json,response_body,response_body_truncated,response_body_bytes,started_at,duration_ms,asset_id,error,masked_fields_json,masker,created_at`

func stampTime(value time.Time) string {
	return value.UTC().Format(time.RFC3339Nano)
}

func parseStamp(value string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, value)
}

func scanExchange(row rowScanner) (Exchange, error) {
	var item Exchange
	var requestHeaders, responseHeaders, maskedFields string
	var requestTruncated, responseTruncated int
	var started, created string
	err := row.Scan(&item.ID, &item.ProjectID, &item.OwnerKind, &item.TaskID, &item.SessionID, &item.ContinuationID, &item.ActorID,
		&item.Method, &item.URL, &item.Scheme, &item.Host, &item.Port, &item.Path, &item.Query,
		&requestHeaders, &item.RequestBody, &requestTruncated, &item.RequestBodyBytes,
		&item.ResponseStatus, &responseHeaders, &item.ResponseBody, &responseTruncated, &item.ResponseBodyBytes,
		&started, &item.DurationMS, &item.AssetID, &item.Error, &maskedFields, &item.Masker, &created)
	if err != nil {
		return Exchange{}, err
	}
	if err := json.Unmarshal([]byte(requestHeaders), &item.RequestHeaders); err != nil {
		return Exchange{}, fmt.Errorf("decode request headers: %w", err)
	}
	if err := json.Unmarshal([]byte(responseHeaders), &item.ResponseHeaders); err != nil {
		return Exchange{}, fmt.Errorf("decode response headers: %w", err)
	}
	if err := json.Unmarshal([]byte(maskedFields), &item.MaskedFields); err != nil {
		return Exchange{}, fmt.Errorf("decode masked fields: %w", err)
	}
	if item.RequestHeaders == nil {
		item.RequestHeaders = Headers{}
	}
	if item.ResponseHeaders == nil {
		item.ResponseHeaders = Headers{}
	}
	if item.MaskedFields == nil {
		item.MaskedFields = []string{}
	}
	item.RequestBodyTruncated = requestTruncated != 0
	item.ResponseBodyTruncated = responseTruncated != 0
	if item.StartedAt, err = parseStamp(started); err != nil {
		return Exchange{}, err
	}
	if item.CreatedAt, err = parseStamp(created); err != nil {
		return Exchange{}, err
	}
	return item, nil
}

func insertExchange(ctx context.Context, tx *sql.Tx, item Exchange) error {
	requestHeaders, err := json.Marshal(item.RequestHeaders)
	if err != nil {
		return err
	}
	responseHeaders, err := json.Marshal(item.ResponseHeaders)
	if err != nil {
		return err
	}
	maskedFields, err := json.Marshal(item.MaskedFields)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO traffic_exchanges (`+exchangeColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		item.ID, item.ProjectID, item.OwnerKind, item.TaskID, item.SessionID, item.ContinuationID, item.ActorID,
		item.Method, item.URL, item.Scheme, item.Host, item.Port, item.Path, item.Query,
		string(requestHeaders), item.RequestBody, boolInt(item.RequestBodyTruncated), item.RequestBodyBytes,
		item.ResponseStatus, string(responseHeaders), item.ResponseBody, boolInt(item.ResponseBodyTruncated), item.ResponseBodyBytes,
		stampTime(item.StartedAt), item.DurationMS, item.AssetID, item.Error, string(maskedFields), item.Masker, stampTime(item.CreatedAt))
	return err
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func readExchange(ctx context.Context, q queryer, scopeColumn, scopeID, exchangeID string) (Exchange, error) {
	row := q.QueryRowContext(ctx, `SELECT `+exchangeColumns+` FROM traffic_exchanges WHERE `+scopeColumn+`=? AND id=?`, scopeID, exchangeID)
	item, err := scanExchange(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Exchange{}, ErrNotFound
	}
	return item, err
}

func listExchanges(ctx context.Context, q queryer, scopeColumn, scopeID string, filter ListFilter) ([]Exchange, error) {
	where := []string{scopeColumn + "=?"}
	args := []any{scopeID}
	if method := strings.ToUpper(strings.TrimSpace(filter.Method)); method != "" {
		where = append(where, "method=?")
		args = append(args, method)
	}
	if owner := strings.TrimSpace(filter.OwnerKind); owner != "" {
		where = append(where, "owner_kind=?")
		args = append(args, owner)
	}
	if assetID := strings.TrimSpace(filter.AssetID); assetID != "" {
		where = append(where, "asset_id=?")
		args = append(args, assetID)
	}
	if filter.Status != 0 {
		where = append(where, "response_status=?")
		args = append(args, filter.Status)
	}
	if filter.StatusClass >= 1 && filter.StatusClass <= 5 {
		where = append(where, "response_status BETWEEN ? AND ?")
		args = append(args, filter.StatusClass*100, filter.StatusClass*100+99)
	}
	if query := strings.ToLower(strings.TrimSpace(filter.Query)); query != "" {
		where = append(where, "(lower(url) LIKE ? OR lower(host) LIKE ? OR lower(method) LIKE ? OR lower(actor_id) LIKE ? OR lower(task_id) LIKE ? OR lower(session_id) LIKE ? OR lower(continuation_id) LIKE ?)")
		like := "%" + query + "%"
		for index := 0; index < 7; index++ {
			args = append(args, like)
		}
	}
	if filter.BeforeCreatedAt != "" && filter.BeforeID != "" {
		beforeCreatedAt := filter.BeforeCreatedAt
		if parsed, err := parseStamp(beforeCreatedAt); err == nil {
			beforeCreatedAt = stampTime(parsed)
		}
		where = append(where, "(created_at<? OR (created_at=? AND id<?))")
		args = append(args, beforeCreatedAt, beforeCreatedAt, filter.BeforeID)
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 200
	}
	if limit > 500 {
		limit = 500
	}
	statement := `SELECT ` + exchangeColumns + ` FROM traffic_exchanges WHERE ` + strings.Join(where, " AND ") + ` ORDER BY created_at DESC,id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := q.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Exchange{}
	for rows.Next() {
		item, err := scanExchange(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func deleteExchange(ctx context.Context, q interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, scopeColumn, scopeID, exchangeID string) error {
	result, err := q.ExecContext(ctx, `DELETE FROM traffic_exchanges WHERE `+scopeColumn+`=? AND id=?`, scopeID, exchangeID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}
