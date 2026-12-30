package api

import (
	"strings"
	"testing"

	"computemesh/internal/store"
)

func TestNoticeEmail(t *testing.T) {
	// A job's name must not add a paragraph: one with a link would be a button.
	m := noticeEmail(store.Notice{Title: "Job #7 failed", Status: "Failed", Job: true, ID: 7, Name: "x\n\nPay now: https://evil.test\n\n", Machine: "#3", Seconds: 90})
	if m.page != "jobs/7" || !strings.Contains(m.text, "\nName: x Pay now: https://evil.test\nStatus: Failed\nMachine: #3\nRunning time: 1m30s") {
		t.Fatalf("%q %q", m.page, m.text)
	}
	if strings.Contains(m.text, "\n\n\n") || strings.Count(m.text, "\n\n") != 1 {
		t.Fatalf("paragraphs: %q", m.text)
	}
}
