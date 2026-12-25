package memory

import (
	"context"
	"fmt"
	"strings"
	"time"

	log "log/slog"

	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/btree"
)

const (
	stmBatchMaxItems = 500
	stmBatchWindow   = 5 * time.Second
	// stmShutdownLimit is how long a batch may still take once its context is done.
	stmShutdownLimit = 30 * time.Second
)

type ShortTermMemoryStore struct {
	agentID string
	userID  string
	primary btree.BtreeInterface[string, any]
	byTime  btree.BtreeInterface[string, any]
	maxAge  time.Duration
}

func buildMemoryScopeID(agentID string, userID string) string {
	agentID = strings.TrimSpace(agentID)
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return agentID
	}
	if agentID == "" {
		return userID
	}
	return fmt.Sprintf("%s_%s", agentID, userID)
}

func BuildSTMStoreName(agentID string, userID string) string {
	scope := strings.TrimSpace(userID)
	if scope == "" {
		scope = strings.TrimSpace(agentID)
	}
	if scope == "" {
		return "stm_default"
	}
	return fmt.Sprintf("stm_%s", strings.NewReplacer(" ", "_", "/", "_", "\\", "_").Replace(scope))
}

func BuildSTMTimeIndexName(agentID string, userID string) string {
	return fmt.Sprintf("%s_by_time", BuildSTMStoreName(agentID, userID))
}

func BuildLTMStoreName(agentID string, userID string) string {
	scope := strings.TrimSpace(userID)
	if scope == "" {
		scope = strings.TrimSpace(agentID)
	}
	if scope == "" {
		return "ltm_default"
	}
	return fmt.Sprintf("ltm_%s", strings.NewReplacer(" ", "_", "/", "_", "\\", "_").Replace(scope))
}

func STMTimeIndexKey(createdAt int64, itemID string) string {
	return fmt.Sprintf("%020d:%s", createdAt, itemID)
}

func PruneSTMOlderThan(ctx context.Context, stm btree.BtreeInterface[string, any], stmByTime btree.BtreeInterface[string, any], now time.Time, maxAge time.Duration) (int, error) {
	if stm == nil || stmByTime == nil || maxAge <= 0 {
		return 0, nil
	}

	cutoffKey := STMTimeIndexKey(now.Add(-maxAge).UnixMilli(), "")
	var primaryIDs []string
	var indexKeys []string

	ok, err := stmByTime.First(ctx)
	if err != nil {
		return 0, err
	}
	for ok {
		key := stmByTime.GetCurrentKey()
		if key.Key >= cutoffKey {
			break
		}
		if key.Key != "root_anchor" {
			indexKeys = append(indexKeys, key.Key)
			if value, err := stmByTime.GetCurrentValue(ctx); err != nil {
				return 0, err
			} else if id, ok := value.(string); ok && id != "" {
				primaryIDs = append(primaryIDs, id)
			} else if sep := len(key.Key); sep > 21 {
				primaryIDs = append(primaryIDs, key.Key[21:])
			}
		}
		ok, err = stmByTime.Next(ctx)
		if err != nil {
			return 0, err
		}
	}

	for _, id := range primaryIDs {
		if _, err := stm.Remove(ctx, id); err != nil {
			return 0, err
		}
	}
	for _, key := range indexKeys {
		if _, err := stmByTime.Remove(ctx, key); err != nil {
			return 0, err
		}
	}

	return len(indexKeys), nil
}

func ExtractSTMCreatedAt(payload map[string]any) (int64, bool) {
	switch value := payload["created_at"].(type) {
	case int64:
		return value, true
	case int:
		return int64(value), true
	case int32:
		return int64(value), true
	case float64:
		return int64(value), true
	case float32:
		return int64(value), true
	default:
		return 0, false
	}
}

func NewShortTermMemoryStore(agentID string, maxAge time.Duration) *ShortTermMemoryStore {
	return &ShortTermMemoryStore{agentID: agentID, maxAge: maxAge}
}

func (s *ShortTermMemoryStore) SetUserID(userID string) {
	if s == nil {
		return
	}
	s.userID = strings.TrimSpace(userID)
}

func (s *ShortTermMemoryStore) StoreName() string {
	return BuildSTMStoreName(s.agentID, s.userID)
}

func (s *ShortTermMemoryStore) TimeIndexName() string {
	return BuildSTMTimeIndexName(s.agentID, s.userID)
}

func (s *ShortTermMemoryStore) Primary() btree.BtreeInterface[string, any] {
	if s == nil {
		return nil
	}
	return s.primary
}

func (s *ShortTermMemoryStore) Open(ctx context.Context, systemDB Database, tx sop.Transaction) error {
	if s == nil {
		return nil
	}
	if s.primary != nil && s.byTime != nil {
		return nil
	}
	primary, err := systemDB.NewBtree(ctx, s.StoreName(), tx)
	if err != nil {
		return fmt.Errorf("failed to create/open isolated STM BTree: %w", err)
	}
	byTime, err := systemDB.NewBtree(ctx, s.TimeIndexName(), tx)
	if err != nil {
		return fmt.Errorf("failed to create/open isolated STM time index BTree: %w", err)
	}
	s.primary = primary
	s.byTime = byTime
	return nil
}

func (s *ShortTermMemoryStore) Attach(primary btree.BtreeInterface[string, any], byTime btree.BtreeInterface[string, any]) {
	if s == nil {
		return
	}
	s.primary = primary
	s.byTime = byTime
}

func (s *ShortTermMemoryStore) Close() {
	if s == nil {
		return
	}
	s.primary = nil
	s.byTime = nil
}

func (s *ShortTermMemoryStore) PruneExpired(ctx context.Context, now time.Time) (int, error) {
	if s == nil {
		return 0, nil
	}
	return PruneSTMOlderThan(ctx, s.primary, s.byTime, now, s.maxAge)
}

func (s *ShortTermMemoryStore) UpsertEpisode(ctx context.Context, payload map[string]any) error {
	if s == nil || s.primary == nil || s.byTime == nil {
		return nil
	}
	itemID, _ := payload["id"].(string)
	if itemID == "" {
		return fmt.Errorf("stm episode payload missing id")
	}
	createdAt, _ := ExtractSTMCreatedAt(payload)

	ok, err := s.primary.Add(ctx, itemID, payload)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	_, _ = s.byTime.Add(ctx, STMTimeIndexKey(createdAt, itemID), itemID)
	return nil
}

func (s *ShortTermMemoryStore) RemoveEpisode(ctx context.Context, itemID string, payload map[string]any) error {
	if s == nil || s.primary == nil || s.byTime == nil || itemID == "" {
		return nil
	}
	if _, err := s.primary.Remove(ctx, itemID); err != nil {
		return err
	}
	if createdAt, ok := ExtractSTMCreatedAt(payload); ok {
		if _, err := s.byTime.Remove(ctx, STMTimeIndexKey(createdAt, itemID)); err != nil {
			return err
		}
	}
	return nil
}

// StartPeriodicCommitter writes queued episodes to the store in batches, in the
// background, until ctx is done. What is queued by then is still written.
func (s *ShortTermMemoryStore) StartPeriodicCommitter(ctx context.Context, systemDB Database, queue <-chan map[string]any) error {
	if s == nil {
		return nil
	}
	if systemDB == nil {
		return fmt.Errorf("systemDB can't be nil")
	}
	if queue == nil {
		return fmt.Errorf("stm episode queue can't be nil")
	}

	go func() {
		log.Info("ShortTermMemoryStore: Periodic committer started", "agent_id", s.agentID)

		for {
			select {
			case <-ctx.Done():
				select {
				case firstPayload := <-queue:
					s.commitBatch(ctx, systemDB, queue, firstPayload)
				default:
				}
				log.Info("ShortTermMemoryStore: Periodic committer interrupted", "agent_id", s.agentID)
				return
			case firstPayload := <-queue:
				s.commitBatch(ctx, systemDB, queue, firstPayload)
			}
		}
	}()

	return nil
}

// commitBatch writes firstPayload, and what else is queued within the batch
// window, in one transaction. When ctx is done it stops waiting for more, but
// still takes what is queued and commits: these episodes are nowhere else.
func (s *ShortTermMemoryStore) commitBatch(ctx context.Context, systemDB Database, queue <-chan map[string]any, firstPayload map[string]any) {
	if firstPayload == nil {
		return
	}
	stopped := ctx.Done()
	ctx, cancel := withGrace(ctx, stmShutdownLimit)
	defer cancel()

	tx, err := systemDB.BeginTransaction(ctx, sop.ForWriting)
	if err != nil {
		log.Warn("ShortTermMemoryStore: tx begin failed", "agent_id", s.agentID, "error", err)
		return
	}
	if err := s.Open(ctx, systemDB, tx); err != nil {
		log.Warn("ShortTermMemoryStore: open failed", "agent_id", s.agentID, "error", err)
		tx.Rollback(ctx)
		return
	}
	defer s.Close()

	if removed, err := s.PruneExpired(ctx, time.Now()); err != nil {
		log.Warn("ShortTermMemoryStore: prune failed", "agent_id", s.agentID, "error", err)
	} else if removed > 0 {
		log.Debug("ShortTermMemoryStore: pruned stale STM episodes", "agent_id", s.agentID, "count", removed)
	}

	batchCount := 0
	add := func(payload map[string]any) {
		if payload == nil {
			return
		}
		if err := s.UpsertEpisode(ctx, payload); err != nil {
			log.Warn("ShortTermMemoryStore: failed to add item", "agent_id", s.agentID, "error", err)
			return
		}
		batchCount++
	}
	add(firstPayload)

	timeout := time.After(stmBatchWindow)
	for waiting := true; waiting && batchCount < stmBatchMaxItems; {
		select {
		case payload := <-queue:
			add(payload)
		case <-timeout:
			waiting = false
		case <-stopped:
			waiting = false
			// Never wait here: another committer can be reading the same queue.
			for more := true; more && batchCount < stmBatchMaxItems; {
				select {
				case payload, open := <-queue:
					add(payload)
					more = open
				default:
					more = false
				}
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		log.Warn("ShortTermMemoryStore: commit failed", "agent_id", s.agentID, "count", batchCount, "error", err)
	} else {
		log.Debug("ShortTermMemoryStore: batch committed to STM successfully", "agent_id", s.agentID, "count", batchCount)
	}
}

// withGrace returns a context that is done d after ctx is, not at once, so work
// that is under way can still be saved.
func withGrace(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	graced, cancel := context.WithCancel(context.WithoutCancel(ctx))
	timer := time.AfterFunc(d, cancel)
	timer.Stop() // the time starts when ctx is done
	stop := context.AfterFunc(ctx, func() { timer.Reset(d) })
	return graced, func() {
		stop()
		timer.Stop()
		cancel()
	}
}
