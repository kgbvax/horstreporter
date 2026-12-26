package main

// chase_figure_coef.go — the correction values behind the chase_check figure
// (chase_figure.go) and the areas whose own test passed. TestChaseReplay with
// HORST_CHASE_REPLAY_FIT prints new values in this form.
//
// Source of these values: the fit of TestChaseReplay on 26 December 2026, with
// 12 areas (JO32, IO91, JM19, KP20, FN31, CM87, PM95, QF22, RF80, KG33, GG66,
// MK82), 250 times and 1.78 million cases per set, ridge penalty 3. The saved
// day 2026-12-25 ended at 21 UTC. They have no test on other days yet. On the
// fit days, some JO32 groups on 20m and 10m miss the limit of 10 points.

// chaseFigureFitDays are the UTC days that served to find the values. They
// never count as a test of them.
var chaseFigureFitDays = []string{"2026-12-22", "2026-12-23", "2026-12-24", "2026-12-25"}

// chaseConfirmedSquares are the home squares (centre of the area) whose own
// replay met every success criterion. A neighbour square is not confirmed.
// JO32 stands here ahead of its test on unused days (26 and 27 December 2026).
// Remove it if that test fails, and do not deploy before the test ran.
var chaseConfirmedSquares = map[string]bool{"JO32": true}

// chaseCoefUsual is the set for a figure with usual values.
var chaseCoefUsual = chaseCoef{
	c0: -3.369, paths: 0.610, usual: 0.355, heard: 2.772, heardPaths: 0.296,
	region: map[string]float64{
		"EU":  -2.293,
		"NA":  -2.064,
		"SA":  0.383,
		"AF":  0.683,
		"AS":  -0.563,
		"JA":  -1.178,
		"OC":  1.229,
		"VK":  0.142,
		"KH6": 1.339,
		"CAR": 0.589,
		"AN":  1.734,
	},
	band: map[string]float64{
		"80m": 0.087,
		"40m": -0.527,
		"30m": 0.664,
		"20m": -0.417,
		"17m": 0.315,
		"15m": -0.133,
		"12m": 0.618,
		"10m": -0.608,
	},
}

// chaseCoefNoUsual is the set for a figure without usual values.
var chaseCoefNoUsual = chaseCoef{
	c0: -2.786, paths: 0.952, heard: 2.950, heardPaths: 0.330,
	region: map[string]float64{
		"EU":  -1.985,
		"NA":  -1.619,
		"SA":  0.525,
		"AF":  0.865,
		"AS":  -0.190,
		"JA":  -1.170,
		"OC":  0.780,
		"VK":  0.255,
		"KH6": 0.944,
		"CAR": 0.344,
		"AN":  1.251,
	},
	band: map[string]float64{
		"80m": -0.036,
		"40m": -0.516,
		"30m": 0.517,
		"20m": -0.384,
		"17m": 0.258,
		"15m": -0.072,
		"12m": 0.655,
		"10m": -0.420,
	},
}
