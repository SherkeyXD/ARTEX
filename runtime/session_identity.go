package runtime

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Migrate a single historical execution-slot identity without deleting its
// files. Multiple old slots may hold divergent histories; refuse to silently
// choose one rather than losing already completed work.
func (j *sessionJournal) migrateAgentIdentity(session *Session, prefix string) (*Session, error) {
	paths, err := filepath.Glob(filepath.Join(filepath.Dir(j.path), "*.json"))
	if err != nil {
		return nil, err
	}
	var candidate string
	var previousID string
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var header struct {
			Data    json.RawMessage `json:"data"`
			ID      string          `json:"id"`
			AgentID string          `json:"agent_id"`
			TaskID  string          `json:"task_id"`
		}
		if json.Unmarshal(data, &header) != nil {
			continue
		}
		if len(header.Data) > 0 {
			var snapshot struct {
				Session struct {
					ID      string `json:"id"`
					AgentID string `json:"agent_id"`
					TaskID  string `json:"task_id"`
				} `json:"session"`
			}
			if json.Unmarshal(header.Data, &snapshot) != nil {
				continue
			}
			header.ID, header.AgentID, header.TaskID = snapshot.Session.ID, snapshot.Session.AgentID, snapshot.Session.TaskID
		}
		if header.ID != session.ID || header.TaskID != session.TaskID || !strings.HasPrefix(header.AgentID, prefix) {
			continue
		}
		if candidate != "" {
			return nil, fmt.Errorf("multiple legacy worker histories for session %q; reconcile them before resuming", session.ID)
		}
		candidate, previousID = path, header.AgentID
	}
	if candidate == "" {
		return session, nil
	}
	old := &sessionJournal{path: candidate}
	restored, err := old.load(session.ID, previousID, session.TaskID)
	if err != nil {
		return nil, err
	}
	restored.AgentID = session.AgentID
	if err := j.checkpoint(restored); err != nil {
		return nil, fmt.Errorf("migrate worker session: %w", err)
	}
	return restored, nil
}
