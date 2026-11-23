package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/SherkeyXD/ARTEX/db"
)

func TestMarkdownEmptyAndSortedFindings(t *testing.T) {
	ts := time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)

	empty := Markdown(Input{
		GeneratedAt: ts,
		AssetCounts: map[string]int{"subdomain": 3, "ip": 2},
	})
	if !strings.Contains(empty, "未命名任务") || !strings.Contains(empty, "ip 2、subdomain 3") {
		t.Fatalf("unexpected empty report header:\n%s", empty)
	}
	if !strings.Contains(empty, "本次未确认漏洞") {
		t.Fatalf("expected empty findings note:\n%s", empty)
	}

	lowPayload, _ := json.Marshal(map[string]any{
		"vulnclass": "info-leak",
		"name":      "Version Disclosure",
		"severity":  "low",
		"summary":   "Server header reveals version.",
	})
	critPayload, _ := json.Marshal(map[string]any{
		"vulnclass": "sqli",
		"name":      "SQL Injection",
		"severity":  "critical",
		"summary":   "Boolean SQLi in /login.",
		"evidence":  map[string]string{"poc": "id=1' OR '1'='1"},
	})
	md := Markdown(Input{
		Title:       "Target Audit",
		Goal:        "Find auth bypass",
		GeneratedAt: ts,
		AssetCounts: map[string]int{"endpoint": 5},
		Findings: []*db.Node{
			{ID: 1, Payload: lowPayload},
			{ID: 2, Payload: critPayload},
		},
	})
	critIdx := strings.Index(md, "[CRITICAL] SQL Injection")
	lowIdx := strings.Index(md, "[LOW] Version Disclosure")
	if critIdx < 0 || lowIdx < 0 || critIdx > lowIdx {
		t.Fatalf("expected critical finding before low finding:\n%s", md)
	}
	if !strings.Contains(md, "id=1' OR '1'='1") {
		t.Fatalf("expected PoC block in report:\n%s", md)
	}
}

func TestFindingsExportsAndFilenames(t *testing.T) {
	ts := time.Date(2026, 11, 23, 12, 30, 0, 0, time.UTC)
	older := ts.Add(-2 * time.Hour)
	newer := ts.Add(-1 * time.Hour)

	fs := []*db.DBFinding{
		{ID: 10, Name: "XSS", VulnClass: "xss", Severity: "medium", Status: "confirmed", TaskDescription: "web", Summary: "Reflected XSS", CreatedAt: older},
		{ID: 11, Name: "RCE ../../etc/passwd", VulnClass: "rce", Severity: "critical", Status: "confirmed", TaskDescription: "api", Summary: "Command exec", Evidence: "whoami -> root", Report: "Full report", CreatedAt: newer},
	}

	summary := FindingsMarkdown(fs, ts)
	if !strings.Contains(summary, "| 严重 | 1 |") || !strings.Contains(summary, "| 中危 | 1 |") {
		t.Fatalf("unexpected severity table:\n%s", summary)
	}
	if strings.Index(summary, "[CRITICAL]") > strings.Index(summary, "[MEDIUM]") {
		t.Fatalf("expected critical before medium:\n%s", summary)
	}

	single := SingleFindingMarkdown(fs[1], ts)
	if !strings.Contains(single, "## 证据") || !strings.Contains(single, "Full report") {
		t.Fatalf("unexpected single finding markdown:\n%s", single)
	}

	name := FindingFilename(fs[1])
	if strings.ContainsAny(name, `/\`) || !strings.HasSuffix(name, ".md") {
		t.Fatalf("unsafe filename %q", name)
	}

	csvBytes := FindingsCSV(fs)
	if !bytes.HasPrefix(csvBytes, []byte("\xEF\xBB\xBF")) {
		t.Fatal("expected UTF-8 BOM prefix on CSV")
	}
	if !strings.Contains(string(csvBytes), "RCE ../../etc/passwd") {
		t.Fatalf("expected finding row in CSV: %s", csvBytes)
	}
}
