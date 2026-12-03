package agent

import (
	"context"

	"github.com/TNduna/VMT-23/db"
)

// FindingRecorder is injected by the host; agents never synthesize or copy
// evidence bodies themselves. Its implementation owns the atomic write.
type FindingRecorder interface {
	Record(context.Context, db.RecordFindingInput, []db.TrafficRef) (*db.RecordedFinding, error)
}

// Tool-use guidance is appended without replacing the user's editable prompt.
// It does not require capture or claim that unavailable traffic tools exist.
const findingTrafficGuidance = "\n\n**Vulnerability traffic evidence (optional)**: when calling report_finding to register a vulnerability, if you have viewed and confirmed HTTP requests/responses supporting the vulnerability conclusion, use traffic_refs to bind real IDs in reproduction order; domain and time are only candidate filtering, not presuming association. For TCP etc. non-HTTP vulnerabilities, uncollected or no exact match, omit or pass [], keep command output, logs and other verifiable evidence in evidence, suggest explaining reason for not binding. Do not guess IDs, nor re-probe target just to supplement packets."

func (t *ToolSet) SetFindingRecorder(r FindingRecorder)   { t.findingRecorder = r }
func (w *Worker) SetFindingRecorder(r FindingRecorder)    { w.findingRecorder = r }
func (p *Planner) SetFindingRecorder(r FindingRecorder)   { p.findingRecorder = r }
func (m *MainAgent) SetFindingRecorder(r FindingRecorder) { m.findingRecorder = r }

