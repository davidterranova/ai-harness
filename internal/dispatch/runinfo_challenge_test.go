package dispatch

import (
	"math"
	"reflect"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

func challengeFooter(agent, cost string) string {
	return "<sub>" + agent + " · claude-opus-5-5 · effort high · 9 turns · 2m · 1 in / 2 out tokens · ~$" + cost + " · v0.15.0 · [run](https://git/run/1)</sub>"
}

func challengeRecord(id, agent string, cost float64, out usage.Outcome) string {
	return usage.Format(usage.Record{Version: usage.Version, RunID: id, Agent: agent, Model: "m", Outcome: out, Usage: usage.Usage{CostUSD: cost}})
}

// TestParseRunsReadsBothAgentsOfAChallengedReport: a challenged refinement report gives one run per
// agent, each with its own cost; the refiner's run never fails because of the challenge, and the
// challenger's fails only when the challenge failed, whatever the findings quote (FR-28, AC-39, AC-40).
func TestParseRunsReadsBothAgentsOfAChallengedReport(t *testing.T) {
	quoted := "📝 refined\n\n**Declined**:\n\n- F-1: the agent stopped: when the job ran out of time\n\n"
	failed := challengeMarker(ChallengeInfo{Outcome: ChallengeFailed})
	done := challengeMarker(ChallengeInfo{Outcome: ChallengeDone, Amend: 1, Declined: 1})
	tests := map[string]struct {
		body string
		want []RunInfo
	}{
		"records, challenge failed": {
			body: quoted + challengeFooter("refiner", "1.50") + "\n" + challengeRecord("9-c1", "refiner", 1.5, usage.OK) + "\n" +
				challengeFooter("challenger", "0.70") + "\n" + challengeRecord("9-c1-challenger", "challenger", 0.7, usage.Failed) + "\n" + failed,
			want: []RunInfo{{"refiner", 1.5, false, false, false}, {"challenger", 0.7, true, false, false}},
		},
		"records, challenge done, quoting a failure text": {
			body: quoted + challengeFooter("refiner", "1.50") + "\n" + challengeRecord("9-c1", "refiner", 1.5, usage.OK) + "\n" +
				challengeFooter("challenger", "0.70") + "\n" + challengeRecord("9-c1-challenger", "challenger", 0.7, usage.OK) + "\n" + done,
			want: []RunInfo{{"refiner", 1.5, false, false, false}, {"challenger", 0.7, false, false, false}},
		},
		"an old one-footer report reads as before": {
			body: "**ai-harness**: the `refiner` agent stopped: x\n\n" + challengeFooter("refiner", "0.40"),
			want: []RunInfo{{"refiner", 0.4, true, false, false}},
		},
		"no run": {body: "board sync moved it", want: []RunInfo{}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := ParseRuns(tc.body); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ParseRuns = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestSpentOnAddsBothCostsOfAChallengedReport: the budget check adds the refiner's and the
// challenger's costs of one report (FR-27, AC-38).
func TestSpentOnAddsBothCostsOfAChallengedReport(t *testing.T) {
	marker := challengeMarker(ChallengeInfo{Outcome: ChallengeDone})
	tests := map[string]string{
		"records": "📝\n" + challengeFooter("refiner", "1.50") + "\n" + challengeRecord("9-c1", "refiner", 1.5, usage.OK) + "\n" +
			challengeFooter("challenger", "0.70") + "\n" + challengeRecord("9-c1-challenger", "challenger", 0.7, usage.OK) + "\n" + marker,
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			s := &Service{Bot: "ai-bot"}
			if got := s.spentOn(4, []forge.Comment{{ID: 1, Author: "ai-bot", Body: body}}); math.Abs(got-2.2) > 1e-9 {
				t.Errorf("spentOn = %v, want 2.2", got)
			}
		})
	}
}

// TestChallengeAndFixMarkersRoundTrip: the markers the round and the `/ai fix` answer write read back
// (FR-29); a fix answer without the marker, posted before the upgrade, reads as none (NFR-4).
func TestChallengeAndFixMarkersRoundTrip(t *testing.T) {
	in := ChallengeInfo{Outcome: ChallengeDone, Amend: 2, Cut: 1, Escalate: 3, Applied: 1, Declined: 1}
	if got, ok := ParseChallenge("text\n" + challengeMarker(in) + "\n"); !ok || got != in || !got.Challenged() || got.Findings() != 6 {
		t.Errorf("ParseChallenge = %+v, %t", got, ok)
	}
	if _, ok := ParseChallenge("> <!-- ai-harness:challenge outcome=done amend=1 cut=0 escalate=0 applied=0 declined=0 -->"); ok {
		t.Error("a quoted marker reads as the engine's")
	}
	for _, challenged := range []bool{true, false} {
		if got, ok := ParseFixAck("🔁\n\n" + retryMarker + "\n" + fixMarker(challenged)); !ok || got != challenged {
			t.Errorf("ParseFixAck(fixMarker(%t)) = %t, %t", challenged, got, ok)
		}
	}
	if _, ok := ParseFixAck("🔁\n\n" + retryMarker); ok {
		t.Error("an answer without the fix marker reads as a fix")
	}
}
