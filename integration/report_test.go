//go:build integration

package integration_test

import (
	"bytes"
	"fmt"
	"html/template"
	"os"
	"sync"
	"testing"
	"time"
)

type reportEvent struct {
	Time    string
	Actor   string
	Action  string
	Details string
}

type reportScenario struct {
	Name     string
	Status   string
	Duration string
	Events   []reportEvent
	started  time.Time
}

type reportCollector struct {
	mu        sync.Mutex
	scenarios []*reportScenario
}

var reports reportCollector

func startScenario(t *testing.T, name string) *reportScenario {
	t.Helper()

	s := &reportScenario{
		Name:    name,
		Status:  "passed",
		started: time.Now(),
	}
	reports.mu.Lock()
	reports.scenarios = append(reports.scenarios, s)
	reports.mu.Unlock()

	t.Cleanup(func() {
		reports.mu.Lock()
		defer reports.mu.Unlock()
		s.Duration = time.Since(s.started).Round(time.Millisecond).String()
		if t.Failed() {
			s.Status = "failed"
		}
	})
	return s
}

func (s *reportScenario) event(actor, action, details string) {
	reports.mu.Lock()
	defer reports.mu.Unlock()
	s.Events = append(s.Events, reportEvent{
		Time:    time.Now().Format("15:04:05.000"),
		Actor:   actor,
		Action:  action,
		Details: details,
	})
}

type reportData struct {
	GeneratedAt string
	Passed      int
	Failed      int
	Scenarios   []*reportScenario
}

func writeReport(path string) error {
	reports.mu.Lock()
	data := reportData{
		GeneratedAt: time.Now().Format(time.RFC3339),
		Scenarios:   reports.scenarios,
	}
	for _, s := range data.Scenarios {
		if s.Status == "failed" {
			data.Failed++
		} else {
			data.Passed++
		}
	}
	reports.mu.Unlock()

	var buf bytes.Buffer
	if err := reportTemplate.Execute(&buf, data); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

var reportFuncs = template.FuncMap{
	"float64": func(v any) float64 {
		switch n := v.(type) {
		case int:
			return float64(n)
		case int64:
			return float64(n)
		case float64:
			return n
		default:
			return 0
		}
	},
	"div": func(a, b float64) float64 {
		if b == 0 {
			return 0
		}
		return a / b
	},
	"mul": func(a, b float64) float64 {
		return a * b
	},
}

var reportTemplate = template.Must(template.New("report").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Integration Test Report</title>

<style>
:root {
    color-scheme: light;
    --background: #ffffff;
    --surface: #f8fafc;
    --border: #e2e8f0;
    --text: #1e293b;
    --muted: #64748b;
    --green: #15803d;
    --green-bg: #f0fdf4;
    --red: #b91c1c;
    --red-bg: #fef2f2;
}

* {
    box-sizing: border-box;
}

body {
    margin: 0;
    padding: 40px 32px;
    background: var(--background);
    color: var(--text);
    font-family: system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif;
    font-size: 17px;
    line-height: 1.6;
}

main {
    max-width: 1500px;
    margin: 0 auto;
}

h1 {
    margin: 0;
    font-size: 34px;
    font-weight: 750;
    letter-spacing: -0.8px;
    line-height: 1.2;
}

h2 {
    margin: 44px 0 20px;
    font-size: 25px;
    font-weight: 700;
    letter-spacing: -0.4px;
}

h3 {
    margin: 0;
    font-size: 21px;
    font-weight: 700;
    overflow-wrap: anywhere;
}

.meta {
    margin-top: 12px;
    margin-bottom: 32px;
    color: var(--muted);
    font-size: 16px;
}

.summary {
    display: flex;
    flex-wrap: wrap;
    gap: 16px;
    margin-bottom: 36px;
}

.metric {
    min-width: 150px;
    padding: 18px 22px;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--surface);
}

.metric-label {
    display: block;
    color: var(--muted);
    font-size: 14px;
    font-weight: 650;
    text-transform: uppercase;
    letter-spacing: 0.5px;
}

.metric-value {
    display: block;
    margin-top: 4px;
    font-size: 28px;
    font-weight: 750;
    line-height: 1.3;
}

.metric-value.passed {
    color: var(--green);
}

.metric-value.failed {
    color: var(--red);
}

.table-wrap {
    width: 100%;
    overflow-x: auto;
    border: 1px solid var(--border);
    border-radius: 8px;
}

table {
    width: 100%;
    border-collapse: collapse;
    text-align: left;
}

th {
    padding: 15px 18px;
    background: var(--surface);
    color: #475569;
    font-size: 14px;
    font-weight: 750;
    text-transform: uppercase;
    letter-spacing: 0.5px;
    white-space: nowrap;
}

td {
    padding: 16px 18px;
    border-top: 1px solid var(--border);
    font-size: 16px;
    vertical-align: top;
}

tbody tr:nth-child(even) {
    background: #fafbfc;
}


.scenario-name {
    font-weight: 650;
    overflow-wrap: anywhere;
}

.duration {
    color: var(--muted);
    font-size: 15px;
    white-space: nowrap;
}

.status {
    display: inline-block;
    padding: 3px 10px;
    border-radius: 5px;
    font-size: 14px;
    font-weight: 750;
    text-transform: uppercase;
    white-space: nowrap;
}

.status.passed {
    background: var(--green-bg);
    color: var(--green);
}

.status.failed {
    background: var(--red-bg);
    color: var(--red);
}

.scenario {
    margin-bottom: 36px;
}

.scenario-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 12px;
    margin-bottom: 14px;
}

.scenario-info {
    display: flex;
    align-items: center;
    gap: 14px;
}

.events {
    overflow-x: auto;
    border: 1px solid var(--border);
    border-radius: 8px;
}

.events table {
    width: 100%;
    min-width: 950px;
    table-layout: auto;
}

.events th {
    padding: 15px 18px;
}

.events td {
    padding: 16px 18px;
    vertical-align: top;
}

.events th:last-child {
    min-width: 450px;
    width: 55%;
}

.event-time {
    color: var(--muted);
    font-family: "SFMono-Regular", Consolas, monospace;
    font-size: 14px;
    white-space: nowrap;
}

.event-actor {
    font-weight: 650;
    overflow-wrap: anywhere;
}

.event-action {
    font-weight: 600;
    overflow-wrap: anywhere;
}

.event-details {
    min-width: 350px;
    max-width: 900px;
    padding: 18px 20px;
    background: #f8fafc;
    color: #1e293b;
    font-family: "SFMono-Regular", Consolas, monospace;
    font-size: 15px;
    font-weight: 450;
    line-height: 1.75;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    word-break: normal;
}

.empty {
    padding: 22px;
    color: var(--muted);
    text-align: center;
}

footer {
    margin-top: 48px;
    padding-top: 18px;
    border-top: 1px solid var(--border);
    color: var(--muted);
    font-size: 14px;
}

@media (max-width: 700px) {
    body {
        padding: 24px 16px;
        font-size: 16px;
    }

    h1 {
        font-size: 28px;
    }

    h2 {
        font-size: 22px;
    }

    .metric {
        flex: 1;
        min-width: 120px;
    }

    .summary-table {
        min-width: 550px;
    }

    .scenario-header {
        align-items: flex-start;
    }
}

tbody tr:hover td {
    background: #e8f7fa;
    border-top: 2px solid #199db5;
    border-bottom: 2px solid #199db5;
}

tbody tr:hover td:first-child {
    border-left: 2px solid #199db5;
}

tbody tr:hover td:last-child {
    border-right: 2px solid #199db5;
}

table {
    border-collapse: separate;
    border-spacing: 0;
}

@media print {
    body {
        padding: 0;
        font-size: 14px;
    }

    .scenario {
        break-inside: avoid;
    }

    .table-wrap,
    .events {
        overflow: visible;
    }

    .events table {
        min-width: 0;
    }
}
</style>
</head>

<body>
<main>
    <header>
        <h1>Integration Test Report</h1>

        <div class="meta">
            Generated {{.GeneratedAt}}
        </div>
    </header>

    <section class="summary">
        <div class="metric">
            <span class="metric-label">Total Scenarios</span>
            <span class="metric-value">{{len .Scenarios}}</span>
        </div>

        <div class="metric">
            <span class="metric-label">Passed</span>
            <span class="metric-value passed">{{.Passed}}</span>
        </div>

        <div class="metric">
            <span class="metric-label">Failed</span>
            <span class="metric-value failed">{{.Failed}}</span>
        </div>
    </section>

    <section>
        <h2>Scenario Summary</h2>

        <div class="table-wrap">
            <table class="summary-table">
                <thead>
                    <tr>
                        <th>Scenario</th>
                        <th>Status</th>
                        <th>Duration</th>
                    </tr>
                </thead>

                <tbody>
                    {{range .Scenarios}}
                    <tr>
                        <td class="scenario-name">{{.Name}}</td>
                        <td>
                            <span class="status {{.Status}}">{{.Status}}</span>
                        </td>
                        <td class="duration">{{.Duration}}</td>
                    </tr>
                    {{else}}
                    <tr>
                        <td colspan="3" class="empty">No scenarios found.</td>
                    </tr>
                    {{end}}
                </tbody>
            </table>
        </div>
    </section>

    <section>
        <h2>Execution Details</h2>

        {{range .Scenarios}}
        <article class="scenario">
            <div class="scenario-header">
                <h3>{{.Name}}</h3>

                <div class="scenario-info">
                    <span class="duration">{{.Duration}}</span>
                    <span class="status {{.Status}}">{{.Status}}</span>
                </div>
            </div>

            <div class="events">
                <table>
                    <thead>
                        <tr>
                            <th>Time</th>
                            <th>Actor</th>
                            <th>Action</th>
                            <th>Details</th>
                        </tr>
                    </thead>

                    <tbody>
                        {{range .Events}}
                        <tr>
                            <td class="event-time">{{.Time}}</td>
                            <td class="event-actor">{{.Actor}}</td>
                            <td class="event-action">{{.Action}}</td>
                            <td class="event-details">{{.Details}}</td>
                        </tr>
                        {{else}}
                        <tr>
                            <td colspan="4" class="empty">No events recorded.</td>
                        </tr>
                        {{end}}
                    </tbody>
                </table>
            </div>
        </article>
        {{else}}
        <div class="empty">No scenarios found.</div>
        {{end}}
    </section>

    <footer>
        Integration Test Report · Generated {{.GeneratedAt}}
    </footer>
</main>
</body>
</html>
`))

func formatIDs(ids []int64) string {
	return fmt.Sprintf("%v", ids)
}
