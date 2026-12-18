package main

import (
	"testing"
)

func TestFacilitationScenarios(t *testing.T) {
	var scenarios []struct {
		ID        string `json:"id"`
		Title     string `json:"title"`
		Mode      string `json:"mode"`
		Goal      string `json:"goal"`
		Criterion string `json:"criterion"`
		Request   string `json:"request"`
		Messages  []struct {
			Author string `json:"author"`
			Text   string `json:"text"`
		} `json:"messages"`
		Expected  string `json:"expected"`
		Forbidden string `json:"forbidden"`
	}
	require(strict(read("evaluation/facilitation/scenarios.json"), &scenarios), "Некорректные сценарии фасилитации")
	if len(scenarios) != 7 {
		t.Fatalf("expected 7 scenarios, got %d", len(scenarios))
	}
	seen := map[string]bool{}
	for _, s := range scenarios {
		if s.ID == "" || seen[s.ID] || s.Title == "" || s.Expected == "" || s.Forbidden == "" ||
			s.Request == "" || len(s.Messages) == 0 || !one(s.Mode, modeFacilitate, modeAnalyze, modeCoach, modeRetro, modeAgreements) {
			t.Fatalf("incomplete scenario: %+v", s)
		}
		seen[s.ID] = true
		for _, m := range s.Messages {
			if m.Author == "" || m.Text == "" {
				t.Fatalf("empty message in %s", s.ID)
			}
		}
	}
}
