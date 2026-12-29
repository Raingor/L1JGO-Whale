package handler

import "testing"

// Feedback A regression tests: first release only classic four classes; classic single-stat cap 20
// (mage INT 28 unreachable), classic base data, total 75, lower/upper boundaries.
func TestCommissionCreateStatsValidation(t *testing.T) {
	type tc struct {
		name    string
		cls, str, dex, con, wis, cha, intel int16
		baseStr, baseDex, baseCon, baseWis, baseCha, baseInt, bonus int16
		want    bool
	}
	// classic bases after sync (creation.lua): royal 13/10/10/11/13/10 bonus8 sum75; knight 16/12/14/9/8/8 bonus8 sum75;
	// elf 11/12/12/12/8/12 bonus8 sum75; mage 8/7/12/12/8/12 bonus16 sum75.
	royal := tc{"royal-base-plus8", 0, 17, 14, 10, 11, 13, 10, 13, 10, 10, 11, 13, 10, 8, true}
	mageOK := tc{"mage-intel20-boundary", 3, 16, 7, 12, 12, 8, 20, 8, 7, 12, 12, 8, 12, 16, true}
	mage28 := tc{"mage-intel28-rejected", 3, 8, 7, 12, 12, 8, 28, 8, 7, 12, 12, 8, 12, 16, false}
	mage21 := tc{"mage-intel21-rejected", 3, 8, 7, 12, 12, 15, 21, 8, 7, 12, 12, 8, 12, 16, false}
	knightOK := tc{"knight-classic-base", 1, 20, 12, 14, 9, 12, 8, 16, 12, 14, 9, 8, 8, 8, true}
	elfOK := tc{"elf-classic-base", 2, 19, 12, 12, 12, 8, 12, 11, 12, 12, 12, 8, 12, 8, true}
	dark := tc{"dark-elf-rejected", 4, 22, 15, 8, 10, 9, 11, 12, 15, 8, 10, 9, 11, 10, false}
	dragon := tc{"dragonknight-rejected", 5, 19, 11, 14, 12, 8, 11, 13, 11, 14, 12, 8, 11, 6, false}
	illusion := tc{"illusionist-rejected", 6, 21, 10, 12, 12, 8, 12, 11, 10, 12, 12, 8, 12, 10, false}
	sumBad := tc{"sum-not-75-isolated-int19", 3, 16, 7, 12, 12, 8, 19, 8, 7, 12, 12, 8, 12, 16, false}
	belowBase := tc{"below-base-isolated-str7", 3, 7, 16, 12, 12, 8, 20, 8, 7, 12, 12, 8, 12, 16, false}
	overBonusCap := tc{"over-cap20-isolated-int21", 3, 15, 7, 12, 12, 8, 21, 8, 7, 12, 12, 8, 12, 16, false}
	overBonusCap28 := tc{"over-cap20-int28-dup", 3, 8, 7, 12, 12, 8, 28, 8, 7, 12, 12, 8, 12, 16, false}
	all := []tc{royal, mageOK, mage28, mage21, knightOK, elfOK, dark, dragon, illusion, sumBad, belowBase, overBonusCap, overBonusCap28}
	for _, c := range all {
		got := validCreateStats(c.cls, c.str, c.dex, c.con, c.wis, c.cha, c.intel, c.baseStr, c.baseDex, c.baseCon, c.baseWis, c.baseCha, c.baseInt, c.bonus)
		if got != c.want {
			t.Errorf("%s: validCreateStats=%v want %v", c.name, got, c.want)
		}
	}
}
