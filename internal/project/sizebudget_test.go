package project

import (
	"maps"
	"strings"
	"testing"
)

// TestTicketBudgetBySize: Decode reads limits.ticket_budget_usd_by_size, refuses an unknown size, a
// value that is not a number or not above 0, and, when both the repository's budget and its ceiling
// are set, a value above the ceiling; each error names the key (FR-1, FR-8, AC-8). Empty and null
// read as unset (EC-6, AC-9), and without the key nothing changes (NFR-1).
func TestTicketBudgetBySize(t *testing.T) {
	base := "workflows: { default: feature, enabled: { feature: 1 } }\n"
	tests := map[string]struct {
		limits  string
		want    map[string]float64
		wantErr string
	}{
		"unset":                        {"", nil, ""},
		"empty":                        {"limits: { ticket_budget_usd_by_size: {} }\n", nil, ""},
		"null":                         {"limits: { ticket_budget_usd_by_size: null }\n", nil, ""},
		"every size":                   {"limits: { ticket_budget_usd_by_size: { small: 10, medium: 20.5, large: 40 } }\n", map[string]float64{"small": 10, "medium": 20.5, "large": 40}, ""},
		"some sizes":                   {"limits: { ticket_budget_usd_by_size: { large: 40 } }\n", map[string]float64{"large": 40}, ""},
		"an unknown size":              {"limits: { ticket_budget_usd_by_size: { huge: 10 } }\n", nil, "limits.ticket_budget_usd_by_size.huge"},
		"a negative value":             {"limits: { ticket_budget_usd_by_size: { small: -1 } }\n", nil, "limits.ticket_budget_usd_by_size.small: must be more than 0"},
		"zero":                         {"limits: { ticket_budget_usd_by_size: { small: 0 } }\n", nil, "limits.ticket_budget_usd_by_size.small: must be more than 0"},
		"a string":                     {"limits: { ticket_budget_usd_by_size: { small: ten } }\n", nil, "limits.ticket_budget_usd_by_size.small: must be a budget in dollars"},
		"a quoted number":              {"limits: { ticket_budget_usd_by_size: { small: \"10\" } }\n", nil, "limits.ticket_budget_usd_by_size.small: must be a budget in dollars"},
		"a list":                       {"limits: { ticket_budget_usd_by_size: [10] }\n", nil, "limits.ticket_budget_usd_by_size: must be a mapping"},
		"above the set ceiling":        {"limits: { ticket_budget_usd: 20, max_ticket_budget_usd: 50, ticket_budget_usd_by_size: { large: 60 } }\n", nil, "limits.ticket_budget_usd_by_size.large: $60.00 is above $50.00"},
		"at the set ceiling":           {"limits: { ticket_budget_usd: 20, max_ticket_budget_usd: 50, ticket_budget_usd_by_size: { large: 50 } }\n", map[string]float64{"large": 50}, ""},
		"the ceiling left to validate": {"limits: { max_ticket_budget_usd: 50, ticket_budget_usd_by_size: { large: 60 } }\n", map[string]float64{"large": 60}, ""},
		"no limit, no ceiling":         {"limits: { ticket_budget_usd: 0, max_ticket_budget_usd: 50, ticket_budget_usd_by_size: { large: 60 } }\n", nil, "must be at least limits.ticket_budget_usd"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cfg, err := Decode([]byte(base + tt.limits))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || !maps.Equal(cfg.TicketBudgetBySize, tt.want) || (tt.want == nil && cfg.TicketBudgetBySize != nil) {
				t.Fatalf("TicketBudgetBySize = %v, %v; want %v", cfg.TicketBudgetBySize, err, tt.want)
			}
		})
	}
}

// TestBudgetCeilingAndSizeBudgets: the base budget and the ceiling in force come from the harness's
// when the repository sets none, and CheckSizeBudgets refuses a value above that ceiling, none when
// the budget is no limit (FR-8, EC-10).
func TestBudgetCeilingAndSizeBudgets(t *testing.T) {
	tests := map[string]struct {
		cfg                Config
		budget, ceiling    float64 // the harness's
		wantBase, wantCeil float64
		wantErr            string
	}{
		"the harness's":              {Config{TicketBudgetBySize: map[string]float64{"large": 40}}, 5, 50, 5, 50, ""},
		"above the harness ceiling":  {Config{TicketBudgetBySize: map[string]float64{"large": 60}}, 5, 50, 5, 50, "limits.ticket_budget_usd_by_size.large: $60.00 is above $50.00"},
		"the repository's budget":    {Config{TicketBudgetUSD: ptr(20), TicketBudgetBySize: map[string]float64{"large": 60}}, 5, 50, 20, 50, "limits.ticket_budget_usd_by_size.large"},
		"a budget above the ceiling": {Config{TicketBudgetUSD: ptr(70), TicketBudgetBySize: map[string]float64{"large": 60}}, 5, 50, 70, 70, ""},
		"no limit, no ceiling":       {Config{TicketBudgetUSD: ptr(0), TicketBudgetBySize: map[string]float64{"small": 10, "large": 600}}, 5, 50, 0, 0, ""},
		"no harness ceiling":         {Config{TicketBudgetBySize: map[string]float64{"large": 600}}, 5, 0, 5, 0, ""},
		"the repository's ceiling":   {Config{MaxTicketBudgetUSD: ptr(30), TicketBudgetBySize: map[string]float64{"large": 40}}, 5, 50, 5, 30, "limits.ticket_budget_usd_by_size.large: $40.00 is above $30.00"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got := tt.cfg.BaseBudget(tt.budget); got != tt.wantBase {
				t.Errorf("BaseBudget = %v, want %v", got, tt.wantBase)
			}
			if got := tt.cfg.BudgetCeiling(tt.budget, tt.ceiling); got != tt.wantCeil {
				t.Errorf("BudgetCeiling = %v, want %v", got, tt.wantCeil)
			}
			err := tt.cfg.CheckSizeBudgets(tt.budget, tt.ceiling)
			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Errorf("CheckSizeBudgets = %v, want %q", err, tt.wantErr)
			}
		})
	}
}
