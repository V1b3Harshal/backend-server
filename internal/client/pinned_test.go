package client

import (
	"testing"
	"time"
)

func TestPinnedSessionRoleAndUsertoken(t *testing.T) {
	ps, err := newPinnedSession("http://user:pass@1.2.3.4:5678")
	if err != nil {
		t.Fatalf("failed creating pinned session: %v", err)
	}

	testCases := []struct {
		cookie   string
		expectedRole string
		expectedToken string
	}{
		{
			cookie:        "1111::2222::1790000000::bg::99",
			expectedRole:  "bg",
			expectedToken: "1111::2222::1790000000::bg",
		},
		{
			cookie:        "aaaa::bbbb::1790000000::su::99",
			expectedRole:  "su",
			expectedToken: "aaaa::bbbb::1790000000::su",
		},
		{
			cookie:        "cccc::dddd::1790000000::ni::99",
			expectedRole:  "ni",
			expectedToken: "cccc::dddd::1790000000::ni",
		},
	}

	for _, tc := range testCases {
		ps.SetCookie(tc.cookie)
		if ps.Role() != tc.expectedRole {
			t.Errorf("expected role %q, got %q", tc.expectedRole, ps.Role())
		}
		if ps.Usertoken() != tc.expectedToken {
			t.Errorf("expected token %q, got %q", tc.expectedToken, ps.Usertoken())
		}
		if !ps.HasValidCookie(15 * time.Hour) {
			t.Errorf("expected cookie to be valid within 15h TTL")
		}
	}

	// Test invalidation
	ps.InvalidateCookie()
	if ps.HasValidCookie(15 * time.Hour) {
		t.Errorf("expected cookie to be invalid after InvalidateCookie()")
	}
	if ps.Role() != "" {
		t.Errorf("expected empty role after InvalidateCookie()")
	}
	if ps.Usertoken() != "" {
		t.Errorf("expected empty token after InvalidateCookie()")
	}
}
