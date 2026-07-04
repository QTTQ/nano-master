package runtime

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/QTTQ/nano-masterai/world"
)

func TestSelectCombatAttackObservationReasonUsesExplicitPriority(t *testing.T) {
	tests := []struct {
		name  string
		event world.ActorAttackedEvent
		want  string
	}{
		{
			name: "fatal protected wins over execution and break",
			event: world.ActorAttackedEvent{
				FatalProtected: true,
				Executed:       true,
				ShieldBroken:   true,
			},
			want: "fatal_protected",
		},
		{
			name: "execution wins over shield break",
			event: world.ActorAttackedEvent{
				Executed:     true,
				ShieldBroken: true,
			},
			want: "executed",
		},
		{
			name: "critical wins over blocked",
			event: world.ActorAttackedEvent{
				Critical: true,
				Blocked:  true,
			},
			want: "critical",
		},
		{
			name: "perfect blocked wins over critical",
			event: world.ActorAttackedEvent{
				PerfectBlocked: true,
				Critical:       true,
			},
			want: "perfect_blocked",
		},
		{
			name: "no observation when no semantic flags",
			event: world.ActorAttackedEvent{
				Damage: 12,
			},
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := selectCombatAttackObservationReason(tt.event)
			if got != tt.want {
				t.Fatalf("expected reason %q, got %q", tt.want, got)
			}
		})
	}
}

func TestBuildCombatAttackObservationKeepsReasonAndTagsInSingleMapping(t *testing.T) {
	tests := []struct {
		name  string
		event world.ActorAttackedEvent
		want  combatAttackObservation
	}{
		{
			name: "tags alone can drive execution reason",
			event: world.ActorAttackedEvent{
				Tags: []world.CombatTag{
					world.CombatTagExecuted,
					world.CombatTagShieldBroken,
				},
			},
			want: combatAttackObservation{
				Reason:     "executed",
				ReasonType: CombatTransitionReasonTypeExecution,
				ResultTags: []world.CombatTag{
					world.CombatTagExecuted,
					world.CombatTagShieldBroken,
				},
			},
		},
		{
			name: "critical blocked mapping stays consistent",
			event: world.ActorAttackedEvent{
				Tags: []world.CombatTag{
					world.CombatTagBlocked,
					world.CombatTagCritical,
				},
			},
			want: combatAttackObservation{
				Reason:     "critical",
				ReasonType: CombatTransitionReasonTypeCritical,
				ResultTags: []world.CombatTag{
					world.CombatTagBlocked,
					world.CombatTagCritical,
				},
			},
		},
		{
			name: "fallback can still derive tags from booleans",
			event: world.ActorAttackedEvent{
				Missed: true,
			},
			want: combatAttackObservation{
				Reason:     "missed",
				ReasonType: CombatTransitionReasonTypeHitQuality,
				ResultTags: []world.CombatTag{
					world.CombatTagMissed,
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildCombatAttackObservation(tt.event)
			if got.Reason != tt.want.Reason {
				t.Fatalf("expected reason %q, got %q", tt.want.Reason, got.Reason)
			}
			if got.ReasonType != tt.want.ReasonType {
				t.Fatalf("expected reasonType %q, got %q", tt.want.ReasonType, got.ReasonType)
			}
			if len(got.ResultTags) != len(tt.want.ResultTags) {
				t.Fatalf("expected resultTags %+v, got %+v", tt.want.ResultTags, got.ResultTags)
			}
			for i := range got.ResultTags {
				if got.ResultTags[i] != tt.want.ResultTags[i] {
					t.Fatalf("expected resultTags %+v, got %+v", tt.want.ResultTags, got.ResultTags)
				}
			}
		})
	}
}

func TestExportCombatAttackObservationRulesKeepsStablePriorityOrder(t *testing.T) {
	r := New()

	rules := r.ExportCombatAttackObservationRules()
	if len(rules) == 0 {
		t.Fatalf("expected exported combat attack observation rules")
	}
	if rules[0].Priority != 0 || rules[0].Tag != world.CombatTagFatalProtected || rules[0].Reason != "fatal_protected" || rules[0].ReasonType != CombatTransitionReasonTypeNearDeath {
		t.Fatalf("expected first exported rule to describe fatal_protected priority, got %+v", rules[0])
	}
	last := rules[len(rules)-1]
	if last.Priority != len(rules)-1 || last.Tag != world.CombatTagGlancing || last.Reason != "glancing" || last.ReasonType != CombatTransitionReasonTypeHitQuality {
		t.Fatalf("expected last exported rule to describe glancing priority, got %+v", last)
	}
}

func TestValidateCombatAttackObservationRulesRejectsDuplicatesAndMissingFields(t *testing.T) {
	if err := validateCombatAttackObservationRules(nil); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("expected empty rules validation error, got %v", err)
	}

	err := validateCombatAttackObservationRules([]combatAttackObservationRule{
		{Tag: world.CombatTagCritical, Reason: "critical", ReasonType: CombatTransitionReasonTypeCritical},
		{Tag: world.CombatTagCritical, Reason: "critical_again", ReasonType: CombatTransitionReasonTypeCritical},
	})
	if err == nil || !strings.Contains(err.Error(), "duplicates tag") {
		t.Fatalf("expected duplicate tag validation error, got %v", err)
	}

	err = validateCombatAttackObservationRules([]combatAttackObservationRule{
		{Tag: world.CombatTagCritical, Reason: "critical", ReasonType: CombatTransitionReasonTypeCritical},
		{Tag: world.CombatTagBlocked, Reason: "critical", ReasonType: CombatTransitionReasonTypeBlock},
	})
	if err == nil || !strings.Contains(err.Error(), "duplicates reason") {
		t.Fatalf("expected duplicate reason validation error, got %v", err)
	}

	err = validateCombatAttackObservationRules([]combatAttackObservationRule{
		{Tag: world.CombatTagCritical, Reason: "critical"},
	})
	if err == nil || !strings.Contains(err.Error(), "empty reasonType") {
		t.Fatalf("expected missing reasonType validation error, got %v", err)
	}
}

func TestCombatAttackObservationRuleSnapshotMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(CombatAttackObservationRuleSnapshot{})
	if err != nil {
		t.Fatalf("marshal empty combat attack observation rule snapshot: %v", err)
	}
	payload := string(data)
	if !strings.Contains(payload, "\"version\":\"\"") {
		t.Fatalf("expected snapshot json to include empty version field, got %s", payload)
	}
	if !strings.Contains(payload, "\"rules\":[]") {
		t.Fatalf("expected snapshot json to include empty rules array, got %s", payload)
	}
}

func TestExportCombatAttackObservationRuleSnapshotKeepsStableVersionAndComparison(t *testing.T) {
	r := New()

	first := r.ExportCombatAttackObservationRuleSnapshot()
	second := r.ExportCombatAttackObservationRuleSnapshot()
	if first.Version == "" || second.Version == "" {
		t.Fatalf("expected exported rule snapshots to carry stable versions, got first=%+v second=%+v", first, second)
	}
	if first.Version != second.Version {
		t.Fatalf("expected unchanged rules to keep same snapshot version, got first=%+v second=%+v", first, second)
	}
	comparison := r.CompareCombatAttackObservationRuleSnapshots(first, second)
	if comparison.Changed {
		t.Fatalf("expected unchanged rule snapshots to compare as unchanged, got %+v", comparison)
	}

	modified := exportCombatAttackObservationRuleSnapshot([]combatAttackObservationRule{
		{Tag: world.CombatTagCritical, Reason: "critical", ReasonType: CombatTransitionReasonTypeCritical},
		{Tag: world.CombatTagBlocked, Reason: "blocked", ReasonType: CombatTransitionReasonTypeBlock},
	})
	changed := compareCombatAttackObservationRuleSnapshots(first, modified)
	if !changed.Changed {
		t.Fatalf("expected changed rule snapshots to compare as changed, got %+v", changed)
	}
	if changed.BeforeVersion == changed.AfterVersion {
		t.Fatalf("expected changed rule snapshots to carry different versions, got %+v", changed)
	}
	if len(changed.RemovedRules) == 0 || changed.RemovedRules[0].Tag != world.CombatTagFatalProtected {
		t.Fatalf("expected changed snapshot comparison to expose removed rules, got %+v", changed)
	}
	if len(changed.ModifiedRules) != 0 {
		t.Fatalf("expected pure removal snapshot comparison not to expose modified rules, got %+v", changed)
	}
}

func TestCompareCombatAttackObservationRuleSnapshotsExposesAddedRemovedAndModifiedRules(t *testing.T) {
	before := exportCombatAttackObservationRuleSnapshot([]combatAttackObservationRule{
		{Tag: world.CombatTagCritical, Reason: "critical", ReasonType: CombatTransitionReasonTypeCritical},
		{Tag: world.CombatTagBlocked, Reason: "blocked", ReasonType: CombatTransitionReasonTypeBlock},
	})
	after := exportCombatAttackObservationRuleSnapshot([]combatAttackObservationRule{
		{Tag: world.CombatTagCritical, Reason: "critical_hit", ReasonType: CombatTransitionReasonTypeCritical},
		{Tag: world.CombatTagExecuted, Reason: "executed", ReasonType: CombatTransitionReasonTypeExecution},
	})

	comparison := compareCombatAttackObservationRuleSnapshots(before, after)
	if !comparison.Changed {
		t.Fatalf("expected rule snapshot comparison to detect changes, got %+v", comparison)
	}
	if len(comparison.AddedRules) != 1 || comparison.AddedRules[0].Tag != world.CombatTagExecuted {
		t.Fatalf("expected added rules to expose executed rule, got %+v", comparison)
	}
	if len(comparison.RemovedRules) != 1 || comparison.RemovedRules[0].Tag != world.CombatTagBlocked {
		t.Fatalf("expected removed rules to expose blocked rule, got %+v", comparison)
	}
	if len(comparison.ModifiedRules) != 1 || comparison.ModifiedRules[0].Before.Tag != world.CombatTagCritical || comparison.ModifiedRules[0].After.Reason != "critical_hit" {
		t.Fatalf("expected modified rules to expose critical rule diff, got %+v", comparison)
	}
}

func TestCombatAttackObservationRuleSnapshotComparisonMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(CombatAttackObservationRuleSnapshotComparison{})
	if err != nil {
		t.Fatalf("marshal empty combat attack observation rule snapshot comparison: %v", err)
	}
	payload := string(data)
	for _, field := range []string{"changed", "beforeVersion", "afterVersion", "beforeCount", "afterCount", "addedCount", "removedCount", "modifiedCount", "addedRules", "removedRules", "modifiedRules"} {
		if !strings.Contains(payload, "\""+field+"\"") {
			t.Fatalf("expected snapshot comparison json to include field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, "\"addedRules\":[]") || !strings.Contains(payload, "\"removedRules\":[]") || !strings.Contains(payload, "\"modifiedRules\":[]") {
		t.Fatalf("expected snapshot comparison json to keep stable empty arrays, got %s", payload)
	}

	comparison := CombatAttackObservationRuleSnapshotComparison{
		Changed:       true,
		BeforeVersion: "before",
		AfterVersion:  "after",
		BeforeCount:   1,
		AfterCount:    2,
		AddedCount:    1,
		RemovedCount:  1,
		ModifiedCount: 1,
		AddedRules: []CombatAttackObservationRuleView{
			{Priority: 0, Tag: world.CombatTagExecuted, Reason: "executed", ReasonType: CombatTransitionReasonTypeExecution},
		},
		RemovedRules: []CombatAttackObservationRuleView{
			{Priority: 1, Tag: world.CombatTagBlocked, Reason: "blocked", ReasonType: CombatTransitionReasonTypeBlock},
		},
		ModifiedRules: []CombatAttackObservationRuleRuleChange{
			{
				Before: CombatAttackObservationRuleView{Priority: 2, Tag: world.CombatTagCritical, Reason: "critical", ReasonType: CombatTransitionReasonTypeCritical},
				After:  CombatAttackObservationRuleView{Priority: 2, Tag: world.CombatTagCritical, Reason: "critical_hit", ReasonType: CombatTransitionReasonTypeCritical},
			},
		},
	}
	data, err = json.Marshal(comparison)
	if err != nil {
		t.Fatalf("marshal non-empty combat attack observation rule snapshot comparison: %v", err)
	}
	payload = string(data)
	if !strings.Contains(payload, "\"addedRules\":[") || !strings.Contains(payload, "\"removedRules\":[") || !strings.Contains(payload, "\"modifiedRules\":[") {
		t.Fatalf("expected non-empty snapshot comparison json arrays, got %s", payload)
	}
	if !strings.Contains(payload, "\"addedCount\":1") || !strings.Contains(payload, "\"removedCount\":1") || !strings.Contains(payload, "\"modifiedCount\":1") {
		t.Fatalf("expected snapshot comparison json to include change counters, got %s", payload)
	}
	if !strings.Contains(payload, "\"reason\":\"executed\"") || !strings.Contains(payload, "\"reason\":\"critical_hit\"") {
		t.Fatalf("expected snapshot comparison json to include changed rule payloads, got %s", payload)
	}
}

func TestCombatAttackObservationRuleReportMarshalJSONKeepsStableContract(t *testing.T) {
	report := CombatAttackObservationRuleReport{}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal empty combat attack observation rule report: %v", err)
	}
	payload := string(data)
	for _, field := range []string{"valid", "healthConclusion", "changeConclusion", "changeScaleConclusion", "changeProfileConclusion", "conclusion", "snapshot", "validationErrors", "comparison"} {
		if !strings.Contains(payload, "\""+field+"\"") {
			t.Fatalf("expected rule report json to include field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, "\"valid\":true") {
		t.Fatalf("expected empty rule report json to mark valid=true, got %s", payload)
	}
	if !strings.Contains(payload, "\"healthConclusion\":\"valid\"") ||
		!strings.Contains(payload, "\"changeConclusion\":\"unchanged\"") ||
		!strings.Contains(payload, "\"changeScaleConclusion\":\"unchanged\"") ||
		!strings.Contains(payload, "\"changeProfileConclusion\":\"unchanged\"") ||
		!strings.Contains(payload, "\"conclusion\":\"healthy_unchanged\"") {
		t.Fatalf("expected empty rule report json to include stable default conclusions, got %s", payload)
	}
	if !strings.Contains(payload, "\"validationErrors\":[]") {
		t.Fatalf("expected rule report json to keep stable empty validationErrors array, got %s", payload)
	}

	snapshot := exportCombatAttackObservationRuleSnapshot([]combatAttackObservationRule{
		{Tag: world.CombatTagCritical, Reason: "critical", ReasonType: CombatTransitionReasonTypeCritical},
	})
	comparison := compareCombatAttackObservationRuleSnapshots(CombatAttackObservationRuleSnapshot{}, snapshot)
	report = buildCombatAttackObservationRuleReport(snapshot, []error{errors.New("rule drift detected")}, comparison)
	data, err = json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal non-empty combat attack observation rule report: %v", err)
	}
	payload = string(data)
	if !strings.Contains(payload, "\"valid\":false") {
		t.Fatalf("expected non-empty rule report json to mark valid=false when validation errors exist, got %s", payload)
	}
	if !strings.Contains(payload, "\"healthConclusion\":\"invalid\"") ||
		!strings.Contains(payload, "\"changeConclusion\":\"added_or_removed\"") ||
		!strings.Contains(payload, "\"changeScaleConclusion\":\"small\"") ||
		!strings.Contains(payload, "\"changeProfileConclusion\":\"small_added_or_removed\"") ||
		!strings.Contains(payload, "\"conclusion\":\"invalid\"") {
		t.Fatalf("expected non-empty rule report json to include invalid/added_or_removed/small/profile conclusions, got %s", payload)
	}
	if !strings.Contains(payload, "\"validationErrors\":[\"rule drift detected\"]") {
		t.Fatalf("expected rule report json to include validation errors, got %s", payload)
	}
	if !strings.Contains(payload, "\"addedRules\":[") || !strings.Contains(payload, "\"version\":\"") {
		t.Fatalf("expected rule report json to include snapshot and comparison payloads, got %s", payload)
	}
}

func TestExportCombatAttackObservationRuleReportAggregatesSnapshotValidationAndComparison(t *testing.T) {
	r := New()

	current := r.ExportCombatAttackObservationRuleSnapshot()
	report := r.ExportCombatAttackObservationRuleReport(CombatAttackObservationRuleSnapshot{})
	if report.Snapshot.Version != current.Version {
		t.Fatalf("expected exported rule report to carry current snapshot, got %+v want version %q", report, current.Version)
	}
	if !report.Valid {
		t.Fatalf("expected default rule report to mark valid=true, got %+v", report)
	}
	if report.HealthConclusion != CombatAttackObservationRuleReportHealthConclusionValid ||
		report.ChangeConclusion != CombatAttackObservationRuleReportChangeConclusionAddedOrRemoved ||
		report.ChangeScaleConclusion != CombatAttackObservationRuleReportChangeScaleConclusionLarge ||
		report.ChangeProfileConclusion != CombatAttackObservationRuleReportChangeProfileConclusionLargeAddedOrRemoved ||
		report.Conclusion != CombatAttackObservationRuleReportConclusionHealthyChanged {
		t.Fatalf("expected default rule report to expose stable conclusions, got %+v", report)
	}
	if len(report.ValidationErrors) != 0 {
		t.Fatalf("expected default rule report validation to pass, got %+v", report.ValidationErrors)
	}
	if !report.Comparison.Changed || len(report.Comparison.AddedRules) == 0 {
		t.Fatalf("expected rule report comparison against empty snapshot to expose added rules, got %+v", report.Comparison)
	}
	if report.Comparison.AddedCount != len(report.Comparison.AddedRules) || report.Comparison.RemovedCount != 0 || report.Comparison.ModifiedCount != 0 {
		t.Fatalf("expected rule report comparison to expose stable change counters, got %+v", report.Comparison)
	}
}

func TestCombatAttackObservationRuleReportSummaryMarshalJSONKeepsStableContract(t *testing.T) {
	data, err := json.Marshal(CombatAttackObservationRuleReportSummary{})
	if err != nil {
		t.Fatalf("marshal empty combat attack observation rule report summary: %v", err)
	}

	payload := string(data)
	for _, field := range []string{
		"changed",
		"valid",
		"currentVersion",
		"baselineVersion",
		"healthConclusion",
		"changeConclusion",
		"changeScaleConclusion",
		"changeProfileConclusion",
		"diagnosticTopics",
		"inspectionProfile",
		"conclusion",
		"beforeCount",
		"afterCount",
		"addedCount",
		"removedCount",
		"modifiedCount",
	} {
		if !strings.Contains(payload, "\""+field+"\"") {
			t.Fatalf("expected rule report summary json to include field %q, got %s", field, payload)
		}
	}
	if !strings.Contains(payload, "\"valid\":true") ||
		!strings.Contains(payload, "\"healthConclusion\":\"valid\"") ||
		!strings.Contains(payload, "\"changeConclusion\":\"unchanged\"") ||
		!strings.Contains(payload, "\"changeScaleConclusion\":\"unchanged\"") ||
		!strings.Contains(payload, "\"changeProfileConclusion\":\"unchanged\"") ||
		!strings.Contains(payload, "\"diagnosticTopics\":[]") ||
		!strings.Contains(payload, "\"inspectionProfile\":\"steady\"") ||
		!strings.Contains(payload, "\"conclusion\":\"healthy_unchanged\"") {
		t.Fatalf("expected empty rule report summary json to include stable default conclusions, got %s", payload)
	}
}

func TestCombatAttackObservationRuleReportSummaryMarshalJSONKeepsStableNonEmptyContract(t *testing.T) {
	summary := CombatAttackObservationRuleReportSummary{
		Changed:                 true,
		Valid:                   true,
		CurrentVersion:          "current-version",
		BaselineVersion:         "baseline-version",
		HealthConclusion:        CombatAttackObservationRuleReportHealthConclusionValid,
		ChangeConclusion:        CombatAttackObservationRuleReportChangeConclusionModified,
		ChangeScaleConclusion:   CombatAttackObservationRuleReportChangeScaleConclusionSmall,
		ChangeProfileConclusion: CombatAttackObservationRuleReportChangeProfileConclusionSmallModified,
		DiagnosticTopics: []CombatAttackObservationRuleReportDiagnosticTopic{
			CombatAttackObservationRuleReportDiagnosticTopicMappingChanged,
			CombatAttackObservationRuleReportDiagnosticTopicIncrementalChange,
		},
		InspectionProfile: CombatAttackObservationRuleReportInspectionProfileIncrementalTuning,
		Conclusion:        CombatAttackObservationRuleReportConclusionHealthyChanged,
		BeforeCount:       10,
		AfterCount:        10,
		AddedCount:        0,
		RemovedCount:      0,
		ModifiedCount:     1,
	}
	data, err := json.Marshal(summary)
	if err != nil {
		t.Fatalf("marshal non-empty combat attack observation rule report summary: %v", err)
	}

	payload := string(data)
	if !strings.Contains(payload, "\"changed\":true") ||
		!strings.Contains(payload, "\"currentVersion\":\"current-version\"") ||
		!strings.Contains(payload, "\"baselineVersion\":\"baseline-version\"") ||
		!strings.Contains(payload, "\"changeConclusion\":\"modified\"") ||
		!strings.Contains(payload, "\"changeProfileConclusion\":\"small_modified\"") ||
		!strings.Contains(payload, "\"diagnosticTopics\":[\"mapping_changed\",\"incremental_change\"]") ||
		!strings.Contains(payload, "\"inspectionProfile\":\"incremental_tuning\"") ||
		!strings.Contains(payload, "\"modifiedCount\":1") {
		t.Fatalf("expected non-empty rule report summary json to include stable summary fields, got %s", payload)
	}
}

func TestExportCombatAttackObservationRuleReportSummaryExposesLightweightChangeOverview(t *testing.T) {
	r := New()

	empty := r.ExportCombatAttackObservationRuleReportSummary(CombatAttackObservationRuleSnapshot{})
	if !empty.Valid || empty.CurrentVersion == "" || empty.BaselineVersion != "" {
		t.Fatalf("expected summary against empty baseline to expose current version and valid state, got %+v", empty)
	}
	if !empty.Changed || empty.ChangeConclusion != CombatAttackObservationRuleReportChangeConclusionAddedOrRemoved {
		t.Fatalf("expected summary against empty baseline to classify as added_or_removed change, got %+v", empty)
	}
	if empty.AddedCount == 0 || empty.RemovedCount != 0 || empty.ModifiedCount != 0 {
		t.Fatalf("expected summary to expose lightweight change counters, got %+v", empty)
	}
	if empty.InspectionProfile != CombatAttackObservationRuleReportInspectionProfileBootstrap ||
		!slices.Equal(empty.DiagnosticTopics, []CombatAttackObservationRuleReportDiagnosticTopic{
			CombatAttackObservationRuleReportDiagnosticTopicBootstrap,
			CombatAttackObservationRuleReportDiagnosticTopicStructureChanged,
			CombatAttackObservationRuleReportDiagnosticTopicHighChangeVolume,
		}) {
		t.Fatalf("expected summary against empty baseline to expose bootstrap diagnostics, got %+v", empty)
	}

	current := r.ExportCombatAttackObservationRuleSnapshot()
	unchanged := r.ExportCombatAttackObservationRuleReportSummary(current)
	if unchanged.CurrentVersion != current.Version || unchanged.BaselineVersion != current.Version {
		t.Fatalf("expected unchanged summary to keep both versions, got %+v", unchanged)
	}
	if unchanged.Changed || unchanged.ChangeConclusion != CombatAttackObservationRuleReportChangeConclusionUnchanged {
		t.Fatalf("expected unchanged summary to report unchanged conclusions, got %+v", unchanged)
	}
	if unchanged.AddedCount != 0 || unchanged.RemovedCount != 0 || unchanged.ModifiedCount != 0 {
		t.Fatalf("expected unchanged summary to keep zero change counters, got %+v", unchanged)
	}
	if unchanged.InspectionProfile != CombatAttackObservationRuleReportInspectionProfileSteady || len(unchanged.DiagnosticTopics) != 0 {
		t.Fatalf("expected unchanged summary to expose steady inspection profile without diagnostics, got %+v", unchanged)
	}
}

func TestBuildCombatAttackObservationRuleReportDerivesStableConclusions(t *testing.T) {
	snapshot := exportCombatAttackObservationRuleSnapshot([]combatAttackObservationRule{
		{Tag: world.CombatTagCritical, Reason: "critical", ReasonType: CombatTransitionReasonTypeCritical},
	})

	unchanged := buildCombatAttackObservationRuleReport(snapshot, nil, CombatAttackObservationRuleSnapshotComparison{})
	if unchanged.HealthConclusion != CombatAttackObservationRuleReportHealthConclusionValid ||
		unchanged.ChangeConclusion != CombatAttackObservationRuleReportChangeConclusionUnchanged ||
		unchanged.ChangeScaleConclusion != CombatAttackObservationRuleReportChangeScaleConclusionUnchanged ||
		unchanged.ChangeProfileConclusion != CombatAttackObservationRuleReportChangeProfileConclusionUnchanged ||
		unchanged.Conclusion != CombatAttackObservationRuleReportConclusionHealthyUnchanged {
		t.Fatalf("expected unchanged rule report conclusions, got %+v", unchanged)
	}

	addedOrRemoved := buildCombatAttackObservationRuleReport(snapshot, nil, CombatAttackObservationRuleSnapshotComparison{
		Changed: true,
		AddedRules: []CombatAttackObservationRuleView{
			{Priority: 0, Tag: world.CombatTagExecuted, Reason: "executed", ReasonType: CombatTransitionReasonTypeExecution},
		},
	})
	if addedOrRemoved.HealthConclusion != CombatAttackObservationRuleReportHealthConclusionValid ||
		addedOrRemoved.ChangeConclusion != CombatAttackObservationRuleReportChangeConclusionAddedOrRemoved ||
		addedOrRemoved.ChangeScaleConclusion != CombatAttackObservationRuleReportChangeScaleConclusionSmall ||
		addedOrRemoved.ChangeProfileConclusion != CombatAttackObservationRuleReportChangeProfileConclusionSmallAddedOrRemoved ||
		addedOrRemoved.Conclusion != CombatAttackObservationRuleReportConclusionHealthyChanged {
		t.Fatalf("expected added_or_removed rule report conclusions, got %+v", addedOrRemoved)
	}

	modified := buildCombatAttackObservationRuleReport(snapshot, nil, CombatAttackObservationRuleSnapshotComparison{
		Changed: true,
		ModifiedRules: []CombatAttackObservationRuleRuleChange{
			{
				Before: CombatAttackObservationRuleView{Priority: 0, Tag: world.CombatTagCritical, Reason: "critical", ReasonType: CombatTransitionReasonTypeCritical},
				After:  CombatAttackObservationRuleView{Priority: 0, Tag: world.CombatTagCritical, Reason: "critical_hit", ReasonType: CombatTransitionReasonTypeCritical},
			},
		},
	})
	if modified.HealthConclusion != CombatAttackObservationRuleReportHealthConclusionValid ||
		modified.ChangeConclusion != CombatAttackObservationRuleReportChangeConclusionModified ||
		modified.ChangeScaleConclusion != CombatAttackObservationRuleReportChangeScaleConclusionSmall ||
		modified.ChangeProfileConclusion != CombatAttackObservationRuleReportChangeProfileConclusionSmallModified ||
		modified.Conclusion != CombatAttackObservationRuleReportConclusionHealthyChanged {
		t.Fatalf("expected modified rule report conclusions, got %+v", modified)
	}

	mixed := buildCombatAttackObservationRuleReport(snapshot, nil, CombatAttackObservationRuleSnapshotComparison{
		Changed: true,
		AddedRules: []CombatAttackObservationRuleView{
			{Priority: 1, Tag: world.CombatTagExecuted, Reason: "executed", ReasonType: CombatTransitionReasonTypeExecution},
		},
		ModifiedRules: []CombatAttackObservationRuleRuleChange{
			{
				Before: CombatAttackObservationRuleView{Priority: 0, Tag: world.CombatTagCritical, Reason: "critical", ReasonType: CombatTransitionReasonTypeCritical},
				After:  CombatAttackObservationRuleView{Priority: 0, Tag: world.CombatTagCritical, Reason: "critical_hit", ReasonType: CombatTransitionReasonTypeCritical},
			},
		},
	})
	if mixed.HealthConclusion != CombatAttackObservationRuleReportHealthConclusionValid ||
		mixed.ChangeConclusion != CombatAttackObservationRuleReportChangeConclusionMixed ||
		mixed.ChangeScaleConclusion != CombatAttackObservationRuleReportChangeScaleConclusionLarge ||
		mixed.ChangeProfileConclusion != CombatAttackObservationRuleReportChangeProfileConclusionLargeMixed ||
		mixed.Conclusion != CombatAttackObservationRuleReportConclusionHealthyChanged {
		t.Fatalf("expected mixed rule report conclusions, got %+v", mixed)
	}

	legacyChanged := buildCombatAttackObservationRuleReport(snapshot, nil, CombatAttackObservationRuleSnapshotComparison{Changed: true})
	if legacyChanged.HealthConclusion != CombatAttackObservationRuleReportHealthConclusionValid ||
		legacyChanged.ChangeConclusion != CombatAttackObservationRuleReportChangeConclusionChanged ||
		legacyChanged.ChangeScaleConclusion != CombatAttackObservationRuleReportChangeScaleConclusionChanged ||
		legacyChanged.ChangeProfileConclusion != CombatAttackObservationRuleReportChangeProfileConclusionChanged ||
		legacyChanged.Conclusion != CombatAttackObservationRuleReportConclusionHealthyChanged {
		t.Fatalf("expected legacy changed rule report conclusions, got %+v", legacyChanged)
	}

	invalid := buildCombatAttackObservationRuleReport(snapshot, []error{errors.New("broken")}, CombatAttackObservationRuleSnapshotComparison{
		Changed: true,
		AddedRules: []CombatAttackObservationRuleView{
			{Priority: 0, Tag: world.CombatTagExecuted, Reason: "executed", ReasonType: CombatTransitionReasonTypeExecution},
		},
	})
	if invalid.HealthConclusion != CombatAttackObservationRuleReportHealthConclusionInvalid ||
		invalid.ChangeConclusion != CombatAttackObservationRuleReportChangeConclusionAddedOrRemoved ||
		invalid.ChangeScaleConclusion != CombatAttackObservationRuleReportChangeScaleConclusionSmall ||
		invalid.ChangeProfileConclusion != CombatAttackObservationRuleReportChangeProfileConclusionSmallAddedOrRemoved ||
		invalid.Conclusion != CombatAttackObservationRuleReportConclusionInvalid {
		t.Fatalf("expected invalid rule report conclusions, got %+v", invalid)
	}
}

func TestBuildCombatAttackObservationRuleReportClassifiesFineGrainedChangeConclusions(t *testing.T) {
	snapshot := exportCombatAttackObservationRuleSnapshot([]combatAttackObservationRule{
		{Tag: world.CombatTagCritical, Reason: "critical", ReasonType: CombatTransitionReasonTypeCritical},
		{Tag: world.CombatTagBlocked, Reason: "blocked", ReasonType: CombatTransitionReasonTypeBlock},
	})

	addedOrRemoved := buildCombatAttackObservationRuleReport(snapshot, nil, compareCombatAttackObservationRuleSnapshots(
		exportCombatAttackObservationRuleSnapshot([]combatAttackObservationRule{
			{Tag: world.CombatTagCritical, Reason: "critical", ReasonType: CombatTransitionReasonTypeCritical},
		}),
		snapshot,
	))
	if addedOrRemoved.ChangeConclusion != CombatAttackObservationRuleReportChangeConclusionAddedOrRemoved {
		t.Fatalf("expected pure structural diff to classify as added_or_removed, got %+v", addedOrRemoved)
	}

	modified := buildCombatAttackObservationRuleReport(snapshot, nil, compareCombatAttackObservationRuleSnapshots(
		exportCombatAttackObservationRuleSnapshot([]combatAttackObservationRule{
			{Tag: world.CombatTagCritical, Reason: "critical_old", ReasonType: CombatTransitionReasonTypeCritical},
			{Tag: world.CombatTagBlocked, Reason: "blocked", ReasonType: CombatTransitionReasonTypeBlock},
		}),
		snapshot,
	))
	if modified.ChangeConclusion != CombatAttackObservationRuleReportChangeConclusionModified {
		t.Fatalf("expected pure mapping diff to classify as modified, got %+v", modified)
	}

	mixed := buildCombatAttackObservationRuleReport(snapshot, nil, compareCombatAttackObservationRuleSnapshots(
		exportCombatAttackObservationRuleSnapshot([]combatAttackObservationRule{
			{Tag: world.CombatTagCritical, Reason: "critical_old", ReasonType: CombatTransitionReasonTypeCritical},
			{Tag: world.CombatTagExecuted, Reason: "executed", ReasonType: CombatTransitionReasonTypeExecution},
		}),
		snapshot,
	))
	if mixed.ChangeConclusion != CombatAttackObservationRuleReportChangeConclusionMixed {
		t.Fatalf("expected mixed diff to classify as mixed, got %+v", mixed)
	}
}

func TestBuildCombatAttackObservationRuleReportClassifiesStableChangeScaleConclusions(t *testing.T) {
	snapshot := exportCombatAttackObservationRuleSnapshot([]combatAttackObservationRule{
		{Tag: world.CombatTagCritical, Reason: "critical", ReasonType: CombatTransitionReasonTypeCritical},
		{Tag: world.CombatTagBlocked, Reason: "blocked", ReasonType: CombatTransitionReasonTypeBlock},
	})

	unchanged := buildCombatAttackObservationRuleReport(snapshot, nil, CombatAttackObservationRuleSnapshotComparison{})
	if unchanged.ChangeScaleConclusion != CombatAttackObservationRuleReportChangeScaleConclusionUnchanged {
		t.Fatalf("expected unchanged diff to classify as unchanged scale, got %+v", unchanged)
	}

	small := buildCombatAttackObservationRuleReport(snapshot, nil, compareCombatAttackObservationRuleSnapshots(
		exportCombatAttackObservationRuleSnapshot([]combatAttackObservationRule{
			{Tag: world.CombatTagCritical, Reason: "critical_old", ReasonType: CombatTransitionReasonTypeCritical},
			{Tag: world.CombatTagBlocked, Reason: "blocked", ReasonType: CombatTransitionReasonTypeBlock},
		}),
		snapshot,
	))
	if small.ChangeScaleConclusion != CombatAttackObservationRuleReportChangeScaleConclusionSmall {
		t.Fatalf("expected single-rule diff to classify as small scale, got %+v", small)
	}

	large := buildCombatAttackObservationRuleReport(snapshot, nil, compareCombatAttackObservationRuleSnapshots(
		exportCombatAttackObservationRuleSnapshot([]combatAttackObservationRule{
			{Tag: world.CombatTagCritical, Reason: "critical_old", ReasonType: CombatTransitionReasonTypeCritical},
			{Tag: world.CombatTagExecuted, Reason: "executed", ReasonType: CombatTransitionReasonTypeExecution},
		}),
		snapshot,
	))
	if large.ChangeScaleConclusion != CombatAttackObservationRuleReportChangeScaleConclusionLarge {
		t.Fatalf("expected multi-rule diff to classify as large scale, got %+v", large)
	}

	legacyChanged := buildCombatAttackObservationRuleReport(snapshot, nil, CombatAttackObservationRuleSnapshotComparison{Changed: true})
	if legacyChanged.ChangeScaleConclusion != CombatAttackObservationRuleReportChangeScaleConclusionChanged {
		t.Fatalf("expected legacy changed diff to classify as changed scale fallback, got %+v", legacyChanged)
	}
}

func TestBuildCombatAttackObservationRuleReportClassifiesStableChangeProfileConclusions(t *testing.T) {
	snapshot := exportCombatAttackObservationRuleSnapshot([]combatAttackObservationRule{
		{Tag: world.CombatTagCritical, Reason: "critical", ReasonType: CombatTransitionReasonTypeCritical},
		{Tag: world.CombatTagBlocked, Reason: "blocked", ReasonType: CombatTransitionReasonTypeBlock},
	})

	unchanged := buildCombatAttackObservationRuleReport(snapshot, nil, CombatAttackObservationRuleSnapshotComparison{})
	if unchanged.ChangeProfileConclusion != CombatAttackObservationRuleReportChangeProfileConclusionUnchanged {
		t.Fatalf("expected unchanged diff to classify as unchanged profile, got %+v", unchanged)
	}

	smallModified := buildCombatAttackObservationRuleReport(snapshot, nil, compareCombatAttackObservationRuleSnapshots(
		exportCombatAttackObservationRuleSnapshot([]combatAttackObservationRule{
			{Tag: world.CombatTagCritical, Reason: "critical_old", ReasonType: CombatTransitionReasonTypeCritical},
			{Tag: world.CombatTagBlocked, Reason: "blocked", ReasonType: CombatTransitionReasonTypeBlock},
		}),
		snapshot,
	))
	if smallModified.ChangeProfileConclusion != CombatAttackObservationRuleReportChangeProfileConclusionSmallModified {
		t.Fatalf("expected single mapping diff to classify as small_modified profile, got %+v", smallModified)
	}

	largeMixed := buildCombatAttackObservationRuleReport(snapshot, nil, compareCombatAttackObservationRuleSnapshots(
		exportCombatAttackObservationRuleSnapshot([]combatAttackObservationRule{
			{Tag: world.CombatTagCritical, Reason: "critical_old", ReasonType: CombatTransitionReasonTypeCritical},
			{Tag: world.CombatTagExecuted, Reason: "executed", ReasonType: CombatTransitionReasonTypeExecution},
		}),
		snapshot,
	))
	if largeMixed.ChangeProfileConclusion != CombatAttackObservationRuleReportChangeProfileConclusionLargeMixed {
		t.Fatalf("expected mixed multi-rule diff to classify as large_mixed profile, got %+v", largeMixed)
	}

	legacyChanged := buildCombatAttackObservationRuleReport(snapshot, nil, CombatAttackObservationRuleSnapshotComparison{Changed: true})
	if legacyChanged.ChangeProfileConclusion != CombatAttackObservationRuleReportChangeProfileConclusionChanged {
		t.Fatalf("expected legacy changed diff to classify as changed profile fallback, got %+v", legacyChanged)
	}
}

func TestCompareCombatAttackObservationRuleSnapshotsTracksStableChangeCounters(t *testing.T) {
	before := exportCombatAttackObservationRuleSnapshot([]combatAttackObservationRule{
		{Tag: world.CombatTagCritical, Reason: "critical", ReasonType: CombatTransitionReasonTypeCritical},
		{Tag: world.CombatTagBlocked, Reason: "blocked", ReasonType: CombatTransitionReasonTypeBlock},
	})
	after := exportCombatAttackObservationRuleSnapshot([]combatAttackObservationRule{
		{Tag: world.CombatTagCritical, Reason: "critical_hit", ReasonType: CombatTransitionReasonTypeCritical},
		{Tag: world.CombatTagExecuted, Reason: "executed", ReasonType: CombatTransitionReasonTypeExecution},
	})

	comparison := compareCombatAttackObservationRuleSnapshots(before, after)
	if comparison.AddedCount != 1 || comparison.RemovedCount != 1 || comparison.ModifiedCount != 1 {
		t.Fatalf("expected snapshot comparison to expose 1/1/1 change counters, got %+v", comparison)
	}
	if comparison.AddedCount != len(comparison.AddedRules) || comparison.RemovedCount != len(comparison.RemovedRules) || comparison.ModifiedCount != len(comparison.ModifiedRules) {
		t.Fatalf("expected snapshot comparison counters to match diff arrays, got %+v", comparison)
	}
}
