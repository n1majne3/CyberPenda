package fgs

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"pentest/internal/owner"
)

type mailboxScan struct {
	root                *os.Root
	directory           *os.File
	cursor              string
	discoveryComplete   bool
	discoveryModTime    time.Time
	discoveryStartStamp time.Time
	receiptsSynced      bool
	receiptsModTime     time.Time
	discoveredThrough   string
	pending             map[string]bool
	watchedReceipts     map[string]string
}

type ScanResult struct {
	DrainResult
	Complete bool `json:"complete"`
}

// ReceivePage bounds directory discovery and settlement separately. Discovery
// must reach EOF before settlement: directory iteration order is not sequence
// order. The durable inventory supplies sorted pages without a full in-memory
// directory listing. Restart repeats discovery; accepted receipts remain valid.
func (s *Service) ReceivePage(ctx context.Context, c owner.Contract, continuation string, limit int) (ScanResult, error) {
	result := ScanResult{DrainResult: DrainResult{Receipts: []Receipt{}}}
	if limit < 1 || limit > 64 {
		return result, errors.New("FGS scan page must be 1 to 64 entries")
	}
	if err := c.Validate(); err != nil {
		return result, err
	}
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	if s.scans == nil {
		s.scans = map[string]*mailboxScan{}
	}
	key := string(c.Kind) + ":" + c.ID + ":" + continuation
	scan := s.scans[key]
	outbox := filepath.Join("graph", "outbox", continuation)
	if scan != nil {
		current, statErr := os.Lstat(c.Workdir)
		opened, rootErr := scan.root.Stat(".")
		if statErr != nil || rootErr != nil || !os.SameFile(current, opened) {
			scan.close()
			delete(s.scans, key)
			scan = nil
		}
	}
	if scan == nil {
		if len(s.scans) >= 64 {
			for scanKey, candidate := range s.scans {
				candidate.close()
				delete(s.scans, scanKey)
				break
			}
		}
		root, err := openMailbox(c, continuation)
		if err != nil {
			return result, err
		}
		dir, err := root.Open(outbox)
		if err != nil {
			root.Close()
			return result, err
		}
		scan = &mailboxScan{root: root, directory: dir, pending: map[string]bool{}, watchedReceipts: map[string]string{}}
		s.scans[key] = scan
	}
	fail := func(err error) (ScanResult, error) { scan.close(); delete(s.scans, key); return result, err }
	settleMax := ""
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	if scan.directory != nil {
		if scan.discoveryComplete {
			info, statErr := scan.directory.Stat()
			if statErr != nil {
				return fail(statErr)
			}
			current, currentErr := scan.root.Stat(outbox)
			if currentErr != nil {
				return fail(currentErr)
			}
			if !os.SameFile(info, current) || !info.ModTime().Equal(scan.discoveryModTime) {
				scan.directory.Close()
				scan.directory = nil
				dir, openErr := scan.root.Open(outbox)
				if openErr != nil {
					return fail(openErr)
				}
				scan.directory = dir
				scan.discoveryComplete = false
				scan.discoveryStartStamp = time.Time{}
			}
		}
		if !scan.discoveryComplete {
			info, statErr := scan.directory.Stat()
			if statErr != nil {
				return fail(statErr)
			}
			if scan.discoveryStartStamp.IsZero() {
				scan.discoveryStartStamp = info.ModTime()
			}
			entries, err := scan.directory.ReadDir(limit)
			if err != nil && !errors.Is(err, io.EOF) {
				return fail(err)
			}
			tx, e := s.db.BeginTx(ctx, nil)
			if e != nil {
				return fail(e)
			}
			for _, entry := range entries {
				name := entry.Name()
				if name == ".publish.lock" || strings.HasSuffix(name, ".tmp") {
					continue
				}
				if !filenamePattern.MatchString(name) {
					tx.Rollback()
					return fail(fmt.Errorf("invalid FGS Outbox entry %s", name))
				}
				if name > scan.discoveredThrough {
					scan.discoveredThrough = name
				}
				if _, e = tx.ExecContext(ctx, `INSERT INTO fgs_outbox_inventory(owner_kind,owner_id,continuation_id,name) VALUES(?,?,?,?) ON CONFLICT DO NOTHING`, c.Kind, c.ID, continuation, name); e != nil {
					tx.Rollback()
					return fail(e)
				}
			}
			if e = tx.Commit(); e != nil {
				return fail(e)
			}
			if !errors.Is(err, io.EOF) {
				return result, nil
			}
			endInfo, endErr := scan.directory.Stat()
			if endErr != nil {
				return fail(endErr)
			}
			if !endInfo.ModTime().Equal(scan.discoveryStartStamp) {
				settleMax, err = s.contiguousInventoryMax(ctx, c, continuation)
				if err != nil {
					return fail(err)
				}
				scan.directory.Close()
				scan.directory = nil
				dir, openErr := scan.root.Open(outbox)
				if openErr != nil {
					return fail(openErr)
				}
				scan.directory = dir
				scan.discoveryStartStamp = time.Time{}
			} else {
				scan.discoveryComplete = true
				scan.discoveryModTime = endInfo.ModTime()
			}
		}
	}
	settleUnbounded := 0
	if scan.discoveryComplete {
		settleUnbounded = 1
	}
	rows, err := s.db.QueryContext(ctx, `SELECT i.name FROM fgs_outbox_inventory i WHERE i.owner_kind=? AND i.owner_id=? AND i.continuation_id=? AND i.name>? AND (?=1 OR i.name<=?) AND NOT EXISTS (SELECT 1 FROM fgs_receipts r WHERE r.owner_kind=i.owner_kind AND r.owner_id=i.owner_id AND r.continuation_id=i.continuation_id AND r.intent_id=substr(i.name,1,length(i.name)-5)) ORDER BY i.name LIMIT ?`, c.Kind, c.ID, continuation, scan.cursor, settleUnbounded, settleMax, limit)
	if err != nil {
		return fail(err)
	}
	files := []string{}
	for rows.Next() {
		var name string
		if err = rows.Scan(&name); err != nil {
			break
		}
		files = append(files, name)
	}
	rowErr := rows.Err()
	rows.Close()
	if err != nil {
		return fail(err)
	}
	if rowErr != nil {
		return fail(rowErr)
	}
	if len(files) > 0 {
		root, err := openMailbox(c, continuation)
		if err != nil {
			return fail(err)
		}
		defer root.Close()
		release, err := mailboxLock(ctx, root, filepath.Join("graph", ".settle.lock"))
		if err != nil {
			return fail(err)
		}
		defer release()
		result.DrainResult, err = s.drainFiles(ctx, c, continuation, root, outbox, files)
		if err != nil {
			return fail(err)
		}
		for _, receipt := range result.Receipts {
			scan.watchReceipt(receipt)
		}
	}
	watchedChanged := false
	for id, want := range scan.watchedReceipts {
		var current string
		err := s.db.QueryRowContext(ctx, `SELECT receipt_json FROM fgs_receipts WHERE owner_kind=? AND owner_id=? AND continuation_id=? AND intent_id=?`, c.Kind, c.ID, continuation, id).Scan(&current)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && current != want) {
			watchedChanged = true
			break
		}
		if err != nil {
			return fail(err)
		}
	}
	receipts := filepath.Join("graph", "receipts", continuation)
	receiptInfo, receiptErr := scan.root.Stat(receipts)
	receiptsChanged := false
	if receiptErr != nil {
		if !errors.Is(receiptErr, os.ErrNotExist) {
			return fail(receiptErr)
		}
		receiptsChanged = true
	} else {
		receiptsChanged = !scan.receiptsSynced || !receiptInfo.ModTime().Equal(scan.receiptsModTime)
	}
	if watchedChanged {
		receiptsChanged = true
	}
	if receiptsChanged {
		if watchedChanged || !scan.receiptsSynced || len(result.Receipts) == 0 {
			watched, projectErr := s.projectReceipts(ctx, c, continuation, scan.root)
			if projectErr != nil {
				return fail(projectErr)
			}
			scan.watchedReceipts = watched
		}
		scan.receiptsSynced = true
		scan.receiptsModTime = time.Time{}
		if receiptErr == nil {
			scan.receiptsModTime = receiptInfo.ModTime()
		}
	}
	if len(files) > 0 {
		receipted := map[string]bool{}
		for _, receipt := range result.Receipts {
			receipted[receipt.ID] = true
		}
		for _, name := range files {
			id := strings.TrimSuffix(name, ".json")
			if receipted[id] {
				delete(scan.pending, id)
			} else {
				scan.pending[id] = true
			}
		}
		scan.cursor = files[len(files)-1]
	}
	if len(files) < limit {
		result.Complete = scan.discoveryComplete
		if scan.discoveryComplete && len(scan.pending) == 0 && scan.discoveredThrough > scan.cursor {
			scan.cursor = scan.discoveredThrough
		} else if len(scan.pending) != 0 {
			scan.cursor = ""
		}
	}
	return result, nil
}

func (s *Service) contiguousInventoryMax(ctx context.Context, c owner.Contract, continuation string) (string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM fgs_outbox_inventory WHERE owner_kind=? AND owner_id=? AND continuation_id=? ORDER BY name`, c.Kind, c.ID, continuation)
	if err != nil {
		return "", err
	}
	max := ""
	expected := 1
	for rows.Next() {
		var name string
		if err = rows.Scan(&name); err != nil {
			rows.Close()
			return "", err
		}
		sequence, parseErr := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, "intent_"), ".json"))
		if parseErr != nil || sequence != expected {
			break
		}
		max = name
		expected++
	}
	rowErr := rows.Err()
	rows.Close()
	if rowErr != nil {
		return "", rowErr
	}
	return max, nil
}

func (scan *mailboxScan) watchReceipt(receipt Receipt) {
	if scan.watchedReceipts == nil {
		scan.watchedReceipts = map[string]string{}
	}
	if receipt.State != "action_required" {
		delete(scan.watchedReceipts, receipt.ID)
		return
	}
	raw, err := json.Marshal(receipt)
	if err == nil {
		scan.watchedReceipts[receipt.ID] = string(raw)
	}
}

func (s *Service) projectReceipts(ctx context.Context, c owner.Contract, continuation string, root *os.Root) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT intent_id,receipt_json FROM fgs_receipts WHERE owner_kind=? AND owner_id=? AND continuation_id=? ORDER BY intent_id`, c.Kind, c.ID, continuation)
	if err != nil {
		return nil, err
	}
	type receiptProjection struct {
		id   string
		body string
	}
	projections := []receiptProjection{}
	for rows.Next() {
		var projection receiptProjection
		if err = rows.Scan(&projection.id, &projection.body); err != nil {
			rows.Close()
			return nil, err
		}
		projections = append(projections, projection)
	}
	rowErr := rows.Err()
	rows.Close()
	if rowErr != nil {
		return nil, rowErr
	}
	receipts := filepath.Join("graph", "receipts", continuation)
	if err = mkdirUnder(root, receipts); err != nil {
		return nil, err
	}
	watched := map[string]string{}
	for _, projection := range projections {
		var receipt Receipt
		if json.Unmarshal([]byte(projection.body), &receipt) == nil && receipt.State == "action_required" {
			watched[projection.id] = projection.body
		}
		path := filepath.Join(receipts, projection.id+".json")
		current, readErr := readRegular(root, path, len(projection.body)+1)
		if readErr == nil && bytes.Equal(current, append([]byte(projection.body), '\n')) {
			continue
		}
		if err = publish(root, path, []byte(projection.body), true); err != nil {
			return nil, err
		}
	}
	return watched, nil
}

func (scan *mailboxScan) close() {
	if scan.directory != nil {
		scan.directory.Close()
		scan.directory = nil
	}
	if scan.root != nil {
		scan.root.Close()
		scan.root = nil
	}
}

func (s *Service) CloseScans() {
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	for _, scan := range s.scans {
		scan.close()
	}
	s.scans = nil
}
