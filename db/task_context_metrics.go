package db

import (
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"time"
)

type ContextSummary struct {
	TotalTokens        int64   `json:"total_tokens"`
	InputTokens        int64   `json:"input_tokens"`
	OutputTokens       int64   `json:"output_tokens"`
	CacheReadTokens    int64   `json:"cache_read_tokens"`
	CacheWriteTokens   int64   `json:"cache_write_tokens"`
	CacheHitRate       float64 `json:"cache_hit_rate"`
	TotalDurationMs    int64   `json:"total_duration_ms"`
	ThinkingDurationMs int64   `json:"thinking_duration_ms"`
	ToolDurationMs     int64   `json:"tool_duration_ms"`
	LLMDurationMs      int64   `json:"llm_duration_ms"`
	StepCount          int     `json:"step_count"`
	LLMCalls           int     `json:"llm_calls"`
	ToolCalls          int     `json:"tool_calls"`
	AvgTokensPerSec    float64 `json:"avg_tokens_per_sec"`
}

type ContextCategory struct {
	Name       string  `json:"name"`
	Category   string  `json:"category"` // tool_output, history, thinking, system, user, tool_use
	Tokens     int64   `json:"tokens"`
	Chars      int64   `json:"chars"`
	Percentage float64 `json:"percentage"`
	Color      string  `json:"color"`
}

type TopToolOutput struct {
	Tool            string `json:"tool"`
	Summary         string `json:"summary"`
	CharCount       int64  `json:"char_count"`
	EstimatedTokens int64  `json:"estimated_tokens"`
	DurationMs      int64  `json:"duration_ms"`
	NodeID          *int64 `json:"node_id,omitempty"`
}

type ContextComposition struct {
	Categories     []ContextCategory `json:"categories"`
	TopToolOutputs []TopToolOutput   `json:"top_tool_outputs"`
}

type WaterfallStep struct {
	ID         int64     `json:"id"`
	NodeID     *int64    `json:"node_id,omitempty"`
	Worker     string    `json:"worker"`
	Kind       string    `json:"kind"` // tool_result, thinking, text, result
	Tool       string    `json:"tool,omitempty"`
	Summary    string    `json:"summary"`
	DurationMs int64     `json:"duration_ms"`
	CharCount  int64     `json:"char_count,omitempty"`
	Tokens     int64     `json:"tokens,omitempty"`
	Timestamp  time.Time `json:"timestamp"`
	OffsetMs   int64     `json:"offset_ms"`
}

type EvolutionTurn struct {
	TurnIndex        int       `json:"turn_index"`
	Worker           string    `json:"worker"`
	NodeID           *int64    `json:"node_id,omitempty"`
	CumulativeInput  int64     `json:"cumulative_input"`
	CumulativeOutput int64     `json:"cumulative_output"`
	CumulativeCache  int64     `json:"cumulative_cache"`
	TurnDurationMs   int64     `json:"turn_duration_ms"`
	TTFTMs           int64     `json:"ttft_ms"`
	ThinkingMs       int64     `json:"thinking_ms"`
	ToolMs           int64     `json:"tool_ms"`
	Timestamp        time.Time `json:"timestamp"`
}

type FleetAgent struct {
	Worker           string `json:"worker"`
	Role             string `json:"role"`
	IntentID         *int64 `json:"intent_id,omitempty"`
	Model            string `json:"model"`
	Calls            int    `json:"calls"`
	InputTokens      int64  `json:"input_tokens"`
	OutputTokens     int64  `json:"output_tokens"`
	CacheReadTokens  int64  `json:"cache_read_tokens"`
	CacheWriteTokens int64  `json:"cache_write_tokens"`
	DurationMs       int64  `json:"duration_ms"`
	StepCount        int    `json:"step_count"`
	ToolCalls        int    `json:"tool_calls"`
	Status           string `json:"status"` // running, completed, idle
}

type TaskContextMetricsReport struct {
	TaskID      int64              `json:"task_id"`
	Summary     ContextSummary     `json:"summary"`
	Composition ContextComposition `json:"composition"`
	Waterfall   []WaterfallStep    `json:"waterfall"`
	Turns       []EvolutionTurn    `json:"turns"`
	Fleet       []FleetAgent       `json:"fleet"`
}

type GlobalContextMetricsReport struct {
	Summary     ContextSummary     `json:"summary"`
	Composition ContextComposition `json:"composition"`
	Fleet       []FleetAgent       `json:"fleet"`
}

type taskActivityStats struct {
	stepCount       int
	toolCalls       int
	thinkingMs      int64
	toolMs          int64
	charToolOutputs int64
	charThinking    int64
	charReplies     int64
	charToolUse     int64
	charDirectives  int64
	top             []TopToolOutput
}

func (d *DB) taskActivityStats(expID int64) (*taskActivityStats, error) {
	stats := &taskActivityStats{top: []TopToolOutput{}}
	rows, err := d.Query(`
SELECT COALESCE(kind,''), COUNT(*),
       COALESCE(SUM(`+activityCharsExpr+`), 0),
       COALESCE(SUM(`+activityDurationExpr+`), 0)
FROM activity
WHERE exploration_id = $1
GROUP BY kind`, expID)
	if err != nil {
		return nil, fmt.Errorf("query task activity composition: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var kind string
		var n int
		var chars, dur int64
		if err := rows.Scan(&kind, &n, &chars, &dur); err != nil {
			return nil, err
		}
		stats.stepCount += n
		switch kind {
		case "tool_result":
			stats.toolCalls += n
			stats.toolMs += dur
			stats.charToolOutputs += chars
		case "tool_use":
			stats.charToolUse += chars
		case "thinking":
			stats.thinkingMs += dur
			stats.charThinking += chars
		case "text":
			stats.charReplies += chars
		case "user":
			stats.charDirectives += chars
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	topRows, err := d.Query(`
SELECT COALESCE(tool,''), COALESCE(summary,''), `+activityCharsExpr+`, `+activityDurationExpr+`, node_id
FROM activity
WHERE exploration_id = $1 AND kind = 'tool_result'
ORDER BY COALESCE(detail_chars, char_length(COALESCE(detail,''))) DESC, id DESC
LIMIT 10`, expID)
	if err != nil {
		return nil, fmt.Errorf("query task top tool outputs: %w", err)
	}
	defer topRows.Close()
	for topRows.Next() {
		var tool, summary string
		var chars, dur int64
		var nodeID sql.NullInt64
		if err := topRows.Scan(&tool, &summary, &chars, &dur, &nodeID); err != nil {
			return nil, err
		}
		var nidPtr *int64
		if nodeID.Valid {
			v := nodeID.Int64
			nidPtr = &v
		}
		stats.top = append(stats.top, TopToolOutput{
			Tool:            tool,
			Summary:         summary,
			CharCount:       chars,
			EstimatedTokens: (chars + 3) / 4,
			DurationMs:      dur,
			NodeID:          nidPtr,
		})
	}
	if err := topRows.Err(); err != nil {
		return nil, err
	}
	return stats, nil
}

// TaskContextMetrics computes fine-grained context composition, step latencies,
// token accounting, and agent fleet performance for a task.
func (d *DB) TaskContextMetrics(taskID int64, expID int64) (*TaskContextMetricsReport, error) {
	taskIDStr := strconv.FormatInt(taskID, 10)
	report := &TaskContextMetricsReport{
		TaskID: taskID,
		Composition: ContextComposition{
			Categories:     []ContextCategory{},
			TopToolOutputs: []TopToolOutput{},
		},
		Waterfall: []WaterfallStep{},
		Turns:     []EvolutionTurn{},
		Fleet:     []FleetAgent{},
	}

	// 1. Query llm_usage ledger for this task
	fleetMap := make(map[string]*FleetAgent)
	primaryFleetByWorker := make(map[string]*FleetAgent)
	var totalLLMLatency int64
	var totalInputTokens, totalOutputTokens, totalCacheRead, totalCacheWrite int64
	var totalCalls int

	usageRows, err := d.Query(`
SELECT COALESCE(NULLIF(worker,''),'(unknown)') AS worker,
       COALESCE(NULLIF(model,''),'(unknown)') AS model,
       COUNT(*),
       COALESCE(SUM(input_tokens), 0),
       COALESCE(SUM(output_tokens), 0),
       COALESCE(SUM(cache_read), 0),
       COALESCE(SUM(cache_write), 0),
       COALESCE(SUM(latency_ms), 0)
FROM llm_usage
WHERE task_id = $1
GROUP BY worker, model
ORDER BY SUM(input_tokens) + SUM(output_tokens) DESC`, taskIDStr)
	if err == nil {
		defer usageRows.Close()
		for usageRows.Next() {
			var w, m string
			var calls int
			var inTok, outTok, cRead, cWrite, lat int64
			if scanErr := usageRows.Scan(&w, &m, &calls, &inTok, &outTok, &cRead, &cWrite, &lat); scanErr == nil {
				totalCalls += calls
				totalInputTokens += inTok
				totalOutputTokens += outTok
				totalCacheRead += cRead
				totalCacheWrite += cWrite
				totalLLMLatency += lat

				fleetKey := w + "|" + m
				role := w
				switch w {
				case "planner":
					role = "任务规划器 (Planner)"
				case "worker":
					role = "意图执行者 (Worker)"
				case "mainagent":
					role = "主对话 Agent (Main)"
				case "goals":
					role = "目标引导 (Goals)"
				}
				agentEntry := &FleetAgent{
					Worker:           w,
					Role:             role,
					Model:            m,
					Calls:            calls,
					InputTokens:      inTok,
					OutputTokens:     outTok,
					CacheReadTokens:  cRead,
					CacheWriteTokens: cWrite,
					DurationMs:       lat,
					Status:           "completed",
				}
				fleetMap[fleetKey] = agentEntry
				if _, exists := primaryFleetByWorker[w]; !exists {
					primaryFleetByWorker[w] = agentEntry
				}
			}
		}
	}

	report.Summary.LLMCalls = totalCalls
	report.Summary.InputTokens = totalInputTokens
	report.Summary.OutputTokens = totalOutputTokens
	report.Summary.CacheReadTokens = totalCacheRead
	report.Summary.CacheWriteTokens = totalCacheWrite
	report.Summary.TotalTokens = totalInputTokens + totalOutputTokens
	report.Summary.LLMDurationMs = totalLLMLatency
	if totalInputTokens+totalCacheRead > 0 {
		report.Summary.CacheHitRate = float64(totalCacheRead) / float64(totalInputTokens+totalCacheRead)
	}

	// 2. Aggregate activity composition & top tool outputs in SQL
	actStats, err := d.taskActivityStats(expID)
	if err != nil {
		return nil, err
	}
	report.Summary.StepCount = actStats.stepCount
	report.Summary.ToolCalls = actStats.toolCalls
	report.Summary.ThinkingDurationMs = actStats.thinkingMs
	report.Summary.ToolDurationMs = actStats.toolMs
	report.Summary.TotalDurationMs = totalLLMLatency + actStats.toolMs
	if report.Summary.OutputTokens > 0 && (totalLLMLatency-actStats.thinkingMs) > 0 {
		genSec := float64(totalLLMLatency-actStats.thinkingMs) / 1000.0
		report.Summary.AvgTokensPerSec = float64(report.Summary.OutputTokens) / genSec
	}
	report.Composition.TopToolOutputs = actStats.top

	// 3. Aggregate per-worker step/tool counts in SQL without double-counting across models
	if len(primaryFleetByWorker) > 0 {
		wfRows, wfErr := d.Query(`
SELECT worker,
       COUNT(*),
       COUNT(*) FILTER (WHERE kind = 'tool_use'),
       MIN(node_id) FILTER (WHERE node_id IS NOT NULL)
FROM activity
WHERE exploration_id = $1 AND COALESCE(worker,'') <> ''
GROUP BY worker`, expID)
		if wfErr == nil {
			defer wfRows.Close()
			for wfRows.Next() {
				var w string
				var steps, tCalls int
				var firstNode sql.NullInt64
				if wfRows.Scan(&w, &steps, &tCalls, &firstNode) == nil {
					if f, ok := primaryFleetByWorker[w]; ok {
						f.StepCount = steps
						f.ToolCalls = tCalls
						if firstNode.Valid {
							v := firstNode.Int64
							f.IntentID = &v
						}
					}
				}
			}
		}
	}

	// 4. Query only waterfall/turn activity rows (bounded to recent 2000 steps)
	const maxWaterfallActivityRows = 2000
	var firstActivityTime time.Time
	_ = d.QueryRow(`SELECT created_at FROM activity WHERE exploration_id = $1 ORDER BY id ASC LIMIT 1`, expID).Scan(&firstActivityTime)

	actRows, err := d.Query(`
SELECT id, node_id, COALESCE(worker,''), COALESCE(kind,''), COALESCE(tool,''), COALESCE(summary,''),
       `+activityDurationExpr+` AS dur_ms,
       CASE WHEN COALESCE(metadata->>'ttft_ms','') ~ '^[0-9]+$' THEN (metadata->>'ttft_ms')::bigint ELSE 0 END AS ttft_ms,
       created_at, input_tokens, output_tokens, cache_read_tokens,
       COALESCE(detail_chars, char_length(COALESCE(detail,''))) AS detail_len
FROM (
	SELECT id, node_id, worker, kind, tool, summary, metadata, created_at,
	       input_tokens, output_tokens, cache_read_tokens, detail_chars, detail
	FROM activity
	WHERE exploration_id = $1 AND kind IN ('tool_result','thinking','text','result')
	ORDER BY id DESC
	LIMIT $2
) recent
ORDER BY id ASC`, expID, maxWaterfallActivityRows)
	if err != nil && err != sql.ErrNoRows {
		return nil, fmt.Errorf("query activities: %w", err)
	}
	defer actRows.Close()

	var prevActivityTime time.Time
	var turnIndex int
	var currentTurnThinkingMs int64
	var currentTurnToolMs int64
	var currentTurnTTFTMs int64

	for actRows.Next() {
		var id int64
		var nodeID sql.NullInt64
		var worker, kind, tool, summary string
		var durMs, ttftMs int64
		var createdAt time.Time
		var inTok, outTok, cRead sql.NullInt64
		var detailLen int64

		if err := actRows.Scan(&id, &nodeID, &worker, &kind, &tool, &summary, &durMs, &ttftMs, &createdAt,
			&inTok, &outTok, &cRead, &detailLen); err != nil {
			continue
		}

		if firstActivityTime.IsZero() {
			firstActivityTime = createdAt
		}

		// Calculate step duration
		duration := durMs
		if duration <= 0 && !prevActivityTime.IsZero() {
			delta := createdAt.Sub(prevActivityTime).Milliseconds()
			if delta > 0 && delta < 300_000 { // clamp to reasonable step window (< 5m)
				duration = delta
			}
		}
		prevActivityTime = createdAt

		var nidPtr *int64
		if nodeID.Valid {
			v := nodeID.Int64
			nidPtr = &v
		}

		switch kind {
		case "tool_result":
			currentTurnToolMs += duration
			report.Waterfall = append(report.Waterfall, WaterfallStep{
				ID:         id,
				NodeID:     nidPtr,
				Worker:     worker,
				Kind:       "tool_result",
				Tool:       tool,
				Summary:    summary,
				DurationMs: duration,
				CharCount:  detailLen,
				Timestamp:  createdAt,
				OffsetMs:   createdAt.Sub(firstActivityTime).Milliseconds(),
			})

		case "thinking":
			currentTurnThinkingMs += duration
			report.Waterfall = append(report.Waterfall, WaterfallStep{
				ID:         id,
				NodeID:     nidPtr,
				Worker:     worker,
				Kind:       "thinking",
				Summary:    summary,
				DurationMs: duration,
				CharCount:  detailLen,
				Timestamp:  createdAt,
				OffsetMs:   createdAt.Sub(firstActivityTime).Milliseconds(),
			})

		case "text":
			report.Waterfall = append(report.Waterfall, WaterfallStep{
				ID:         id,
				NodeID:     nidPtr,
				Worker:     worker,
				Kind:       "text",
				Summary:    summary,
				DurationMs: duration,
				CharCount:  detailLen,
				Timestamp:  createdAt,
				OffsetMs:   createdAt.Sub(firstActivityTime).Milliseconds(),
			})

		case "result":
			turnIndex++
			if ttftMs > 0 {
				currentTurnTTFTMs = ttftMs
			}
			turnDur := durMs
			if turnDur <= 0 {
				turnDur = currentTurnThinkingMs + currentTurnToolMs
			}

			var curIn, curOut, curCache int64
			if inTok.Valid {
				curIn = inTok.Int64
			}
			if outTok.Valid {
				curOut = outTok.Int64
			}
			if cRead.Valid {
				curCache = cRead.Int64
			}

			report.Turns = append(report.Turns, EvolutionTurn{
				TurnIndex:        turnIndex,
				Worker:           worker,
				NodeID:           nidPtr,
				CumulativeInput:  curIn,
				CumulativeOutput: curOut,
				CumulativeCache:  curCache,
				TurnDurationMs:   turnDur,
				TTFTMs:           currentTurnTTFTMs,
				ThinkingMs:       currentTurnThinkingMs,
				ToolMs:           currentTurnToolMs,
				Timestamp:        createdAt,
			})

			// Reset per-turn accumulators
			currentTurnThinkingMs = 0
			currentTurnToolMs = 0
			currentTurnTTFTMs = 0
		}
	}

	// Compute context composition breakdown
	activityChars := actStats.charToolOutputs + actStats.charThinking + actStats.charReplies + actStats.charToolUse + actStats.charDirectives
	var estSystemPromptChars int64
	if activityChars > 0 {
		estSystemPromptChars = 8000
	}
	totalChars := activityChars + estSystemPromptChars

	addCat := func(name, cat string, chars int64, color string) {
		var pct float64
		if totalChars > 0 {
			pct = float64(chars) / float64(totalChars) * 100.0
		}
		report.Composition.Categories = append(report.Composition.Categories, ContextCategory{
			Name:       name,
			Category:   cat,
			Chars:      chars,
			Tokens:     (chars + 3) / 4,
			Percentage: pct,
			Color:      color,
		})
	}

	addCat("工具返回 (Tool Outputs)", "tool_output", actStats.charToolOutputs, "#f59e0b")
	addCat("历史对话 (History)", "history", actStats.charReplies, "#3b82f6")
	addCat("思考过程 (Thinking)", "thinking", actStats.charThinking, "#8b5cf6")
	addCat("工具指令 (Tool Calls)", "tool_use", actStats.charToolUse, "#06b6d4")
	addCat("系统提示 (System Prompt)", "system", estSystemPromptChars, "#64748b")
	if actStats.charDirectives > 0 {
		addCat("任务指令 (Directives)", "user", actStats.charDirectives, "#10b981")
	}

	// Sort categories descending by tokens
	sort.Slice(report.Composition.Categories, func(i, j int) bool {
		return report.Composition.Categories[i].Chars > report.Composition.Categories[j].Chars
	})

	// Flatten fleet agents into slice
	for _, f := range fleetMap {
		report.Fleet = append(report.Fleet, *f)
	}
	sort.Slice(report.Fleet, func(i, j int) bool {
		return report.Fleet[i].InputTokens+report.Fleet[i].OutputTokens > report.Fleet[j].InputTokens+report.Fleet[j].OutputTokens
	})

	return report, nil
}

// GlobalContextMetrics computes system-wide context composition, step latencies,
// token accounting, and agent fleet performance.
func (d *DB) GlobalContextMetrics(days int) (*GlobalContextMetricsReport, error) {
	if days <= 0 {
		days = 30
	}
	cutoff := time.Now().AddDate(0, 0, -days)

	report := &GlobalContextMetricsReport{
		Composition: ContextComposition{
			Categories:     []ContextCategory{},
			TopToolOutputs: []TopToolOutput{},
		},
		Fleet: []FleetAgent{},
	}

	fleetMap := make(map[string]*FleetAgent)
	var totalLLMLatency int64
	var totalInputTokens, totalOutputTokens, totalCacheRead, totalCacheWrite int64
	var totalCalls int

	usageRows, err := d.Query(`
SELECT COALESCE(NULLIF(worker,''),'(unknown)') AS worker,
       COALESCE(NULLIF(model,''),'(unknown)') AS model,
       COUNT(*),
       COALESCE(SUM(input_tokens), 0),
       COALESCE(SUM(output_tokens), 0),
       COALESCE(SUM(cache_read), 0),
       COALESCE(SUM(cache_write), 0),
       COALESCE(SUM(latency_ms), 0)
FROM llm_usage
WHERE ts >= $1
GROUP BY worker, model
ORDER BY SUM(input_tokens) + SUM(output_tokens) DESC`, cutoff)
	if err != nil {
		return nil, fmt.Errorf("query llm usage: %w", err)
	}
	defer usageRows.Close()
	for usageRows.Next() {
		var w, m string
		var calls int
		var inTok, outTok, cRead, cWrite, lat int64
		if err := usageRows.Scan(&w, &m, &calls, &inTok, &outTok, &cRead, &cWrite, &lat); err != nil {
			return nil, err
		}
		totalCalls += calls
		totalInputTokens += inTok
		totalOutputTokens += outTok
		totalCacheRead += cRead
		totalCacheWrite += cWrite
		totalLLMLatency += lat

		fleetKey := w + "|" + m
		role := w
		switch w {
		case "planner":
			role = "任务规划器 (Planner)"
		case "worker":
			role = "意图执行者 (Worker)"
		case "mainagent":
			role = "主对话 Agent (Main)"
		case "goals":
			role = "目标引导 (Goals)"
		}
		fleetMap[fleetKey] = &FleetAgent{
			Worker:           w,
			Role:             role,
			Model:            m,
			Calls:            calls,
			InputTokens:      inTok,
			OutputTokens:     outTok,
			CacheReadTokens:  cRead,
			CacheWriteTokens: cWrite,
			DurationMs:       lat,
			Status:           "completed",
		}
	}
	if err := usageRows.Err(); err != nil {
		return nil, err
	}

	report.Summary.LLMCalls = totalCalls
	report.Summary.InputTokens = totalInputTokens
	report.Summary.OutputTokens = totalOutputTokens
	report.Summary.CacheReadTokens = totalCacheRead
	report.Summary.CacheWriteTokens = totalCacheWrite
	report.Summary.TotalTokens = totalInputTokens + totalOutputTokens
	report.Summary.LLMDurationMs = totalLLMLatency
	if totalInputTokens+totalCacheRead > 0 {
		report.Summary.CacheHitRate = float64(totalCacheRead) / float64(totalInputTokens+totalCacheRead)
	}

	activityStats, err := d.globalActivityStats(cutoff)
	if err != nil {
		return nil, err
	}
	report.Summary.StepCount = activityStats.stepCount
	report.Summary.ToolCalls = activityStats.toolCalls
	report.Summary.ThinkingDurationMs = activityStats.thinkingMs
	report.Summary.ToolDurationMs = activityStats.toolMs
	report.Summary.TotalDurationMs = totalLLMLatency + activityStats.toolMs
	if report.Summary.OutputTokens > 0 && (totalLLMLatency-activityStats.thinkingMs) > 0 {
		genSec := float64(totalLLMLatency-activityStats.thinkingMs) / 1000.0
		report.Summary.AvgTokensPerSec = float64(report.Summary.OutputTokens) / genSec
	}
	report.Composition.TopToolOutputs = activityStats.top

	activityChars := activityStats.charToolOutputs + activityStats.charThinking + activityStats.charReplies + activityStats.charToolUse + activityStats.charDirectives
	var estSystemPromptChars int64
	if activityChars > 0 {
		estSystemPromptChars = 8000
	}
	totalChars := activityChars + estSystemPromptChars

	addCat := func(name, cat string, chars int64, color string) {
		var pct float64
		if totalChars > 0 {
			pct = float64(chars) / float64(totalChars) * 100.0
		}
		report.Composition.Categories = append(report.Composition.Categories, ContextCategory{
			Name:       name,
			Category:   cat,
			Chars:      chars,
			Tokens:     (chars + 3) / 4,
			Percentage: pct,
			Color:      color,
		})
	}

	addCat("工具返回 (Tool Outputs)", "tool_output", activityStats.charToolOutputs, "#f59e0b")
	addCat("历史对话 (History)", "history", activityStats.charReplies, "#3b82f6")
	addCat("思考过程 (Thinking)", "thinking", activityStats.charThinking, "#8b5cf6")
	addCat("工具指令 (Tool Calls)", "tool_use", activityStats.charToolUse, "#06b6d4")
	addCat("系统提示 (System Prompt)", "system", estSystemPromptChars, "#64748b")
	if activityStats.charDirectives > 0 {
		addCat("任务指令 (Directives)", "user", activityStats.charDirectives, "#10b981")
	}

	sort.Slice(report.Composition.Categories, func(i, j int) bool {
		return report.Composition.Categories[i].Chars > report.Composition.Categories[j].Chars
	})

	for _, f := range fleetMap {
		report.Fleet = append(report.Fleet, *f)
	}
	sort.Slice(report.Fleet, func(i, j int) bool {
		return report.Fleet[i].InputTokens+report.Fleet[i].OutputTokens > report.Fleet[j].InputTokens+report.Fleet[j].OutputTokens
	})

	return report, nil
}

// activityCharsExpr reads the stored character count and falls back to measuring
// detail only for rows written before that column existed.
const activityCharsExpr = `COALESCE(detail_chars, char_length(COALESCE(detail,'')))`

// activityDurationExpr reads step duration from metadata without loading detail.
const activityDurationExpr = `CASE
	WHEN COALESCE(metadata->>'duration_ms','') ~ '^[0-9]+$' AND (metadata->>'duration_ms')::bigint > 0
		THEN (metadata->>'duration_ms')::bigint
	WHEN COALESCE(metadata->>'total_ms','') ~ '^[0-9]+$'
		THEN (metadata->>'total_ms')::bigint
	ELSE 0
END`

type globalActivityStats struct {
	stepCount       int
	toolCalls       int
	thinkingMs      int64
	toolMs          int64
	charToolOutputs int64
	charThinking    int64
	charReplies     int64
	charToolUse     int64
	charDirectives  int64
	top             []TopToolOutput
}

// globalActivityStats aggregates context composition in SQL. It never selects
// activity.detail, so a dashboard poll does not detoast tool-output bodies.
func (d *DB) globalActivityStats(cutoff time.Time) (*globalActivityStats, error) {
	stats := &globalActivityStats{top: []TopToolOutput{}}
	rows, err := d.Query(`
SELECT COALESCE(kind,''), COUNT(*),
       COALESCE(SUM(`+activityCharsExpr+`), 0),
       COALESCE(SUM(`+activityDurationExpr+`), 0)
FROM activity
WHERE created_at >= $1
GROUP BY kind`, cutoff)
	if err != nil {
		return nil, fmt.Errorf("query activity composition: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var kind string
		var n int
		var chars, dur int64
		if err := rows.Scan(&kind, &n, &chars, &dur); err != nil {
			return nil, err
		}
		stats.stepCount += n
		switch kind {
		case "tool_result":
			stats.toolMs += dur
			stats.charToolOutputs += chars
		case "tool_use":
			stats.toolCalls += n
			stats.charToolUse += chars
		case "thinking":
			stats.thinkingMs += dur
			stats.charThinking += chars
		case "text", "result":
			stats.charReplies += chars
		case "intent", "directive":
			stats.charDirectives += chars
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	topRows, err := d.Query(`
SELECT COALESCE(tool,''), COALESCE(summary,''), `+activityCharsExpr+`, `+activityDurationExpr+`
FROM activity
WHERE created_at >= $1 AND kind = 'tool_result'
ORDER BY detail_chars DESC NULLS LAST, id DESC
LIMIT 10`, cutoff)
	if err != nil {
		return nil, fmt.Errorf("query top tool outputs: %w", err)
	}
	defer topRows.Close()
	for topRows.Next() {
		var tool, summary string
		var chars, dur int64
		if err := topRows.Scan(&tool, &summary, &chars, &dur); err != nil {
			return nil, err
		}
		stats.top = append(stats.top, TopToolOutput{
			Tool:            tool,
			Summary:         summary,
			CharCount:       chars,
			EstimatedTokens: (chars + 3) / 4,
			DurationMs:      dur,
		})
	}
	if err := topRows.Err(); err != nil {
		return nil, err
	}
	return stats, nil
}
