package domain

import "testing"

func TestTransactionValidate(t *testing.T) {
	cases := []struct {
		name string
		tx   Transaction
		want bool
	}{
		{
			name: "valid",
			tx:   Transaction{Amount: 100, Category: "еда", Date: "2024-02-29"},
			want: false,
		},
		{
			name: "zero amount",
			tx:   Transaction{Amount: 0, Category: "еда"},
			want: true,
		},
		{
			name: "negative amount",
			tx:   Transaction{Amount: -1, Category: "еда"},
			want: true,
		},
		{
			name: "empty category",
			tx:   Transaction{Amount: 100},
			want: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := tc.tx.Validate()
			if (err != nil) != tc.want {
				t.Fatalf("Transaction.Validate() error = %v, want error: %v", err, tc.want)
			}
		})
	}
}

func TestMoney(t *testing.T) {
	for text, want := range map[string]Money{"0.01": 1, "0.30": 30, "3e-1": 30, "0.1000": 10, "999999999999.99": MaxMoney} {
		if got, err := ParseMoney(text); err != nil || got != want {
			t.Errorf("ParseMoney(%q) = %v, %v; want %v", text, got, err, want)
		}
	}
	for _, text := range []string{"0", "-0.01", "0.001", "0.109", "1000000000000", "1e99999", "NaN"} {
		if got, err := ParseMoney(text); err == nil {
			t.Errorf("ParseMoney(%q) unexpectedly returned %v", text, got)
		}
	}
	if got := MaxMoney.Decimal(); got != "999999999999.99" {
		t.Errorf("maximum = %q", got)
	}
}

func TestCategoryKey(t *testing.T) {
	for category, want := range map[string]string{
		"\u00a0Straße \t": "strasse", " ΕΛΛΆΣ ": "ελλάσ", " A  - B ": "a  - b", " É ": "é", " E\u0301 ": "e\u0301", "\t\u2003": "",
	} {
		if got := CategoryKey(category); got != want {
			t.Errorf("CategoryKey(%q) = %q; want %q", category, got, want)
		}
	}
}

func TestValidDate(t *testing.T) {
	for _, date := range []string{"", "0000-01-01", "2025-02-29", "2025-01-2", "2025-01-01T00:00:00Z"} {
		if ValidDate(date) {
			t.Errorf("invalid date accepted: %q", date)
		}
	}
}

func TestBudgetValidate(t *testing.T) {
	cases := []struct {
		name   string
		budget Budget
		want   bool
	}{
		{
			name:   "positive limit",
			budget: Budget{Category: "еда", Limit: 5000},
			want:   false,
		},
		{
			name:   "zero limit",
			budget: Budget{Category: "еда", Limit: 0},
			want:   true,
		},
		{
			name:   "negative limit",
			budget: Budget{Category: "еда", Limit: -1},
			want:   true,
		},
		{
			name:   "empty category",
			budget: Budget{Limit: 5000},
			want:   true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := tc.budget.Validate()
			if (err != nil) != tc.want {
				t.Fatalf("Budget.Validate() error = %v, want error: %v", err, tc.want)
			}
		})
	}
}
