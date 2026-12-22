package domain

import (
	"math"
	"math/bits"
	"strings"
	"testing"
	"time"
)

func TestCode39(t *testing.T) {
	seen := map[uint16]rune{}
	for sign, v := range code39 {
		if bits.OnesCount16(v) != 3 {
			t.Errorf("%c has %d wide elements, want 3", sign, bits.OnesCount16(v))
		}
		if other, dup := seen[v]; dup {
			t.Errorf("%c and %c look the same", sign, other)
		}
		seen[v] = sign
	}
	// Each sign is 6 narrow + 3 wide = 15 wide, 3 signs with 2 gaps = 47,
	// plus two quiet zones of 10. A sign has 5 bars.
	got := string(Barcode("a"))
	if !strings.Contains(got, `viewBox="0 0 67 40"`) || strings.Count(got, "M") != 15 {
		t.Errorf("wrong symbol: %s", got)
	}
	if Barcode("Ä") != "" {
		t.Error("a sign outside Code 39 must give no symbol")
	}
}

func TestBookValue(t *testing.T) {
	// 5 years = 1826.25 days; 2024-01-01 to 2026-01-01 = 731 days.
	a := Asset{Price: 1000, Bought: "2024-01-01", Place: AtDepot}
	if got, want := a.BookValue(5, "2026-01-01"), 599.73; math.Abs(got-want) > 0.001 {
		t.Errorf("value %v, want %v", got, want)
	}
	if a.BookValue(5, "2030-01-01") != 0 || a.BookValue(0, "2024-01-01") != 0 {
		t.Error("an old asset or one without a life has no value")
	}
	if a.BookValue(5, "2023-01-01") != 1000 {
		t.Error("the value must not rise above the price")
	}
}

func TestBusyShare(t *testing.T) {
	day := func(n int) time.Time { return time.Date(2026, 1, n, 0, 0, 0, 0, time.UTC) }
	stays := []Stay{
		{Place: AtDepot, From: day(1), To: day(11)},   // 5 days after the 6th
		{Place: AtOutlet, From: day(11), To: day(21)}, // 10 days
		{Place: AtDepot, From: day(21)},               // 5 days until the 26th
	}
	if got := busyShare(stays, day(6), day(26)); math.Abs(got-50) > 1e-9 {
		t.Errorf("share %v, want 50", got)
	}
	if busyShare(nil, day(1), day(2)) != 0 {
		t.Error("no stays must give 0")
	}
}

func TestDueDays(t *testing.T) {
	a := Asset{Place: AtOutlet, Since: time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local)}
	if got := nextCheck(a, 90); got != "2026-04-01" {
		t.Errorf("first check %s", got)
	}
	a.SeenAt = time.Date(2026, 2, 1, 12, 0, 0, 0, time.Local)
	if got := nextCheck(a, 90); got != "2026-05-02" {
		t.Errorf("next check %s", got)
	}
	a.Place = AtDepot
	if nextCheck(a, 90) != "" {
		t.Error("no checks in a depot")
	}
	a.Bought = "2025-03-15"
	if got := nextService(a, 12); got != "2026-03-15" {
		t.Errorf("first service %s", got)
	}
	a.Serviced = "2026-01-10"
	if got := nextService(a, 6); got != "2026-07-10" {
		t.Errorf("next service %s", got)
	}
}

func TestAverage(t *testing.T) {
	now := time.Date(2026, 3, 31, 10, 0, 0, 0, time.Local)
	sales := []Sale{{Month: "2026-03", Cases: 99}, {Month: "2026-02", Cases: 10}, {Month: "2025-12", Cases: 20}, {Month: "2025-11", Cases: 99}}
	if avg, n := average(sales, now); avg != 15 || n != 2 {
		t.Errorf("average %v of %d months, want 15 of 2", avg, n)
	}
}

func TestCleanTag(t *testing.T) {
	if got := CleanTag(" *ck-0001* "); got != "CK-0001" {
		t.Errorf("got %s", got)
	}
	if validTag("A") || validTag("A B") || !validTag("CK-0001") {
		t.Error("wrong rule for tags")
	}
}
