package portal

import "testing"

func TestTrustInAndOut(t *testing.T) {
	for name, c := range map[string]struct {
		types   []string
		cents   []int64
		balance int64
		want    []int64 // nil when it can't be told
	}{
		"by type":              {[]string{"deposit", "withdrawal", "transfer_to_operating", "refund"}, []int64{900, 100, 200, 50}, 550, []int64{900, -100, -200, -50}},
		"a reversed deposit":   {[]string{"deposit", "reversal", "deposit"}, []int64{900, 900, 500}, 500, []int64{900, -900, 500}},
		"a reversed transfer":  {[]string{"deposit", "transfer_to_operating", "reversal"}, []int64{900, 300, 300}, 900, []int64{900, -300, 300}},
		"two that could be":    {[]string{"deposit", "adjustment", "adjustment"}, []int64{900, 100, 100}, 900, nil},
		"doesn't add up":       {[]string{"deposit"}, []int64{900}, 800, nil},
		"nothing in the trust": {nil, nil, 0, nil},
	} {
		t.Run(name, func(t *testing.T) {
			entries := make([]TrustEntry, len(c.types))
			for i := range entries {
				entries[i] = TrustEntry{Type: c.types[i], AmountCents: c.cents[i]}
			}
			ok := inAndOut(entries, c.balance)
			if len(c.types) == 0 {
				if !ok {
					t.Error("an empty trust account isn't settled")
				}
				return
			}
			if ok != (c.want != nil) {
				t.Fatalf("settled = %v", ok)
			}
			want := c.want
			if want == nil {
				want = c.cents
			}
			for i, e := range entries {
				if e.AmountCents != want[i] {
					t.Errorf("entry %d is %d, want %d", i, e.AmountCents, want[i])
				}
			}
		})
	}
}

func TestEntryWords(t *testing.T) {
	for in, want := range map[string]string{
		"Payment yCAfyBFDSSyNCRKrlkfRtA":                                "Online payment",
		"Payment 1042":                                                  "Payment 1042",
		"Initial deposit":                                               "Initial deposit",
		"Applied (invoice 01a2cdb1-5cd8-7b99-bb45-cc5ac98a0f72)":        "Applied",
		"Payment for the appraisal of the house on Elm Street in March": "Payment for the appraisal of the house on Elm Street in March",
	} {
		if got := entryWords(in); got != want {
			t.Errorf("entryWords(%q) = %q, want %q", in, got, want)
		}
	}
}
