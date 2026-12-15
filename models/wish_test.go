package models

import "testing"

func TestValidWishClaimProgress(t *testing.T) {
	cases := []struct {
		progress string
		want     bool
	}{
		{WishClaimPlanned, true},
		{WishClaimBought, true},
		{WishClaimGiven, true},
		{"", false},
		{"Bought", false},
		{"wrapped", false},
		{WishClaimActive, false},
	}
	for _, c := range cases {
		if got := ValidWishClaimProgress(c.progress); got != c.want {
			t.Errorf("ValidWishClaimProgress(%q) = %v, want %v", c.progress, got, c.want)
		}
	}
}
