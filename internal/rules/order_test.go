package rules

import (
	"math"
	"reflect"
	"testing"
)

// The path and the switch add income up per currency: in map order the last bits of a sum would
// change from run to run, and with them a figure that sits on a rounding edge.
func TestTheProjectionIsTheSameToTheLastBit(t *testing.T) {
	var lines []YoCLine
	for i, c := range []string{"AAA", "BBB", "CCC", "DDD", "EEE", "FFF", "GGG"} {
		f := float64(i)
		lines = append(lines, YoCLine{Weight: 7 + f/3, YieldPct: 2.1 + f/7, WithholdingPct: 15, GrowthPct: 4.3, PriceGrowthPct: 3.7, Currency: c, BuyCurrency: c})
	}
	lines = append(lines, YoCLine{Weight: 11, YieldPct: 3.3, GrowthPct: 3.1, PriceGrowthPct: 5.9, Fund: true, Currency: "AAA", BuyCurrency: "AAA"})
	first := ProjectYoC(lines, 12345.67, 891.01, 30, 2.3)
	for i := range 200 {
		if again := ProjectYoC(lines, 12345.67, 891.01, 30, 2.3); !reflect.DeepEqual(first, again) {
			t.Fatalf("run %d differs in its last year: %+v and %+v", i+2, first[29], again[29])
		}
	}
	m := map[string]float64{"AAA": 0.1, "BBB": 0.2, "CCC": 0.3, "DDD": 1e9, "EEE": 0.7, "FFF": 1e-7}
	want := math.Float64bits(total(m))
	for range 200 {
		if math.Float64bits(total(m)) != want {
			t.Fatal("the proceeds' total depends on the map's order")
		}
	}
}
