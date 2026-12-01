package agent

import (
	"strings"
	"testing"
)

func TestPlannerDefaultPromptAllowsParallelSixIntentWave(t *testing.T) {
	if !strings.Contains(plannerDefaultTmpl, "up to 6") {
		t.Fatalf("plannerDefaultTmpl missing up-to-6 wave batch guidance")
	}
	if !strings.Contains(plannerDefaultTmpl, "parallel wave of 3–6") {
		t.Fatalf("plannerDefaultTmpl missing 3–6 parallel wave guidance")
	}
	if !strings.Contains(plannerDefaultTmpl, "Serial exploit chains: dispatch step by step") {
		t.Fatalf("plannerDefaultTmpl lost serial exploit chain guardrail")
	}
}
