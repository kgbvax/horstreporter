package main

// chase_figure_coef.go — the correction values behind the chase_check figure
// (chase_figure.go) and the areas whose own test passed. TestChaseReplay with
// HORST_CHASE_REPLAY_FIT prints new values in this form.
//
// Source of these values: a fit on 28 December 2026 with 12 areas (JO32, IO91,
// JM19, KP20, FN31, CM87, PM95, QF22, RF80, KG33, GG66, MK82), 403 times on six
// days and 2.88 million cases per shared set. Hours without reports are missing
// on 23 and 24 December. The first values, one shared pair from the days up to
// 25 December, failed their test for JO32 on 26 and 27 December: the stated
// chances were too high. So these two days are days of the fit now, and each of
// the 12 areas has its own pair. The own values have no test on other days yet.

// chaseFigureFitDays are the UTC days that served to find the values. They
// never count as a test of them.
var chaseFigureFitDays = []string{"2026-12-22", "2026-12-23", "2026-12-24", "2026-12-25", "2026-12-26", "2026-12-27"}

// chaseConfirmedSquares are the home squares (centre of the area) whose own
// replay met every success criterion on days outside the fit. A neighbour
// square is not confirmed. No area passed such a test yet.
var chaseConfirmedSquares = map[string]bool{}

// chaseCoefUsual is the shared set for a figure with usual values.
var chaseCoefUsual = chaseCoef{
	c0: -3.421, paths: 0.608, usual: 0.369, heard: 2.778, heardPaths: 0.292,
	region: map[string]float64{"EU": -2.350, "NA": -2.125, "SA": 0.314, "AF": 0.650, "AS": -0.586, "JA": -1.176, "OC": 1.219, "VK": 0.180, "KH6": 1.433, "CAR": 0.576, "AN": 1.866},
	band:   map[string]float64{"80m": 0.058, "40m": -0.605, "30m": 0.626, "20m": -0.476, "17m": 0.331, "15m": -0.115, "12m": 0.671, "10m": -0.490},
}

// chaseCoefNoUsual is the shared set for a figure without usual values.
var chaseCoefNoUsual = chaseCoef{
	c0: -2.823, paths: 0.963, heard: 2.966, heardPaths: 0.329,
	region: map[string]float64{"EU": -2.018, "NA": -1.653, "SA": 0.477, "AF": 0.849, "AS": -0.208, "JA": -1.167, "OC": 0.767, "VK": 0.274, "KH6": 1.012, "CAR": 0.334, "AN": 1.333},
	band:   map[string]float64{"80m": -0.043, "40m": -0.548, "30m": 0.508, "20m": -0.403, "17m": 0.238, "15m": -0.070, "12m": 0.638, "10m": -0.321},
}

// chaseAreaCoef holds the own values of an area by its home square. The fit
// pulls them toward the shared ones.
var chaseAreaCoef = map[string]*chaseCoefPair{
	"JO32": {
		usual: chaseCoef{
			c0: -3.895, paths: 0.680, usual: 0.393, heard: 2.703, heardPaths: 0.254,
			region: map[string]float64{"EU": -1.819, "NA": -2.618, "SA": 0.598, "AF": 1.048, "AS": -0.688, "JA": -1.606, "OC": 1.099, "VK": 0.094, "KH6": 1.251, "CAR": 0.748, "AN": 1.892},
			band:   map[string]float64{"80m": 0.180, "40m": -0.559, "30m": 0.821, "20m": -0.615, "17m": 0.807, "15m": -0.232, "12m": 0.867, "10m": -1.270},
		},
		noUsual: chaseCoef{
			c0: -2.821, paths: 0.954, heard: 2.962, heardPaths: 0.320,
			region: map[string]float64{"EU": -1.086, "NA": -2.027, "SA": 0.556, "AF": 1.418, "AS": -0.112, "JA": -1.637, "OC": 0.415, "VK": 0.030, "KH6": 0.712, "CAR": 0.406, "AN": 1.326},
			band:   map[string]float64{"80m": -0.073, "40m": -0.521, "30m": 0.579, "20m": -0.398, "17m": 0.727, "15m": -0.033, "12m": 0.743, "10m": -1.024},
		},
	},
	"IO91": {
		usual: chaseCoef{
			c0: -3.482, paths: 0.772, usual: 0.354, heard: 2.532, heardPaths: 0.306,
			region: map[string]float64{"EU": -1.228, "NA": -2.560, "SA": 0.600, "AF": 0.777, "AS": -0.764, "JA": -1.861, "OC": 1.079, "VK": 0.219, "KH6": 1.194, "CAR": 0.658, "AN": 1.887},
			band:   map[string]float64{"80m": 0.455, "40m": -0.702, "30m": 1.134, "20m": -0.484, "17m": 0.369, "15m": -0.246, "12m": 0.598, "10m": -1.124},
		},
		noUsual: chaseCoef{
			c0: -2.492, paths: 0.995, heard: 2.741, heardPaths: 0.359,
			region: map[string]float64{"EU": -0.156, "NA": -1.994, "SA": 0.578, "AF": 1.091, "AS": -0.368, "JA": -1.941, "OC": 0.409, "VK": 0.056, "KH6": 0.646, "CAR": 0.355, "AN": 1.324},
			band:   map[string]float64{"80m": 0.222, "40m": -0.606, "30m": 0.971, "20m": -0.318, "17m": 0.358, "15m": -0.133, "12m": 0.523, "10m": -1.016},
		},
	},
	"JM19": {
		usual: chaseCoef{
			c0: -4.122, paths: 0.638, usual: 0.427, heard: 2.628, heardPaths: 0.269,
			region: map[string]float64{"EU": -1.417, "NA": -2.556, "SA": 0.348, "AF": 0.896, "AS": -0.370, "JA": -1.484, "OC": 0.962, "VK": -0.176, "KH6": 1.277, "CAR": 0.661, "AN": 1.858},
			band:   map[string]float64{"80m": 0.430, "40m": -0.357, "30m": 0.840, "20m": -0.115, "17m": -0.174, "15m": -0.186, "12m": 0.165, "10m": -0.602},
		},
		noUsual: chaseCoef{
			c0: -3.353, paths: 0.924, heard: 2.772, heardPaths: 0.312,
			region: map[string]float64{"EU": -0.177, "NA": -1.853, "SA": 0.343, "AF": 1.090, "AS": -0.319, "JA": -1.679, "OC": 0.439, "VK": -0.254, "KH6": 0.798, "CAR": 0.300, "AN": 1.313},
			band:   map[string]float64{"80m": 0.343, "40m": -0.102, "30m": 0.679, "20m": -0.033, "17m": -0.288, "15m": -0.089, "12m": 0.053, "10m": -0.563},
		},
	},
	"KP20": {
		usual: chaseCoef{
			c0: -3.851, paths: 0.592, usual: 0.452, heard: 2.929, heardPaths: 0.426,
			region: map[string]float64{"EU": -1.576, "NA": -2.352, "SA": 0.120, "AF": 1.086, "AS": -0.594, "JA": -1.446, "OC": 1.152, "VK": 0.110, "KH6": 1.243, "CAR": 0.365, "AN": 1.892},
			band:   map[string]float64{"80m": 0.317, "40m": -0.462, "30m": 0.790, "20m": -0.666, "17m": 0.668, "15m": -0.285, "12m": 0.523, "10m": -0.885},
		},
		noUsual: chaseCoef{
			c0: -2.800, paths: 0.841, heard: 3.133, heardPaths: 0.496,
			region: map[string]float64{"EU": -0.261, "NA": -2.027, "SA": -0.039, "AF": 1.171, "AS": 0.064, "JA": -1.212, "OC": 0.481, "VK": -0.057, "KH6": 0.696, "CAR": -0.139, "AN": 1.323},
			band:   map[string]float64{"80m": 0.297, "40m": -0.367, "30m": 0.759, "20m": -0.377, "17m": 0.576, "15m": -0.194, "12m": 0.262, "10m": -0.956},
		},
	},
	"FN31": {
		usual: chaseCoef{
			c0: -3.380, paths: 0.637, usual: 0.321, heard: 3.067, heardPaths: 0.307,
			region: map[string]float64{"EU": -2.244, "NA": -1.579, "SA": 0.619, "AF": 0.561, "AS": -1.384, "JA": -1.776, "OC": 1.190, "VK": 0.168, "KH6": 1.417, "CAR": 1.114, "AN": 1.913},
			band:   map[string]float64{"80m": 0.442, "40m": -0.629, "30m": 0.415, "20m": -0.412, "17m": 0.628, "15m": -0.296, "12m": 0.603, "10m": -0.751},
		},
		noUsual: chaseCoef{
			c0: -2.459, paths: 0.871, heard: 3.286, heardPaths: 0.353,
			region: map[string]float64{"EU": -1.668, "NA": -0.534, "SA": 0.959, "AF": 0.664, "AS": -1.635, "JA": -1.959, "OC": 0.621, "VK": 0.059, "KH6": 0.943, "CAR": 1.182, "AN": 1.369},
			band:   map[string]float64{"80m": 0.295, "40m": -0.551, "30m": 0.274, "20m": -0.310, "17m": 0.551, "15m": -0.205, "12m": 0.549, "10m": -0.603},
		},
	},
	"CM87": {
		usual: chaseCoef{
			c0: -2.886, paths: 0.668, usual: 0.412, heard: 2.633, heardPaths: 0.452,
			region: map[string]float64{"EU": -3.069, "NA": -1.897, "SA": 0.520, "AF": 0.084, "AS": -0.929, "JA": -1.392, "OC": 1.445, "VK": 0.708, "KH6": 1.773, "CAR": 0.876, "AN": 1.882},
			band:   map[string]float64{"80m": -0.044, "40m": -0.541, "30m": 0.929, "20m": -0.520, "17m": 0.460, "15m": -0.215, "12m": 0.781, "10m": -0.849},
		},
		noUsual: chaseCoef{
			c0: -2.180, paths: 1.047, heard: 2.839, heardPaths: 0.495,
			region: map[string]float64{"EU": -2.971, "NA": -1.011, "SA": 0.783, "AF": 0.015, "AS": -0.802, "JA": -1.193, "OC": 0.983, "VK": 0.674, "KH6": 1.413, "CAR": 0.771, "AN": 1.340},
			band:   map[string]float64{"80m": -0.175, "40m": -0.474, "30m": 0.755, "20m": -0.384, "17m": 0.329, "15m": -0.198, "12m": 0.678, "10m": -0.532},
		},
	},
	"PM95": {
		usual: chaseCoef{
			c0: -3.501, paths: 0.453, usual: 0.331, heard: 3.048, heardPaths: 0.215,
			region: map[string]float64{"EU": -2.347, "NA": -2.245, "SA": 0.115, "AF": 0.237, "AS": -0.305, "JA": -1.176, "OC": 1.590, "VK": 0.597, "KH6": 1.652, "CAR": 0.002, "AN": 1.880},
			band:   map[string]float64{"80m": -0.148, "40m": -0.345, "30m": 0.412, "20m": -0.277, "17m": 0.418, "15m": -0.123, "12m": 0.445, "10m": -0.382},
		},
		noUsual: chaseCoef{
			c0: -2.726, paths: 0.733, heard: 3.288, heardPaths: 0.278,
			region: map[string]float64{"EU": -2.034, "NA": -1.755, "SA": 0.094, "AF": 0.098, "AS": 0.485, "JA": -1.167, "OC": 1.191, "VK": 0.932, "KH6": 1.273, "CAR": -0.455, "AN": 1.337},
			band:   map[string]float64{"80m": -0.249, "40m": -0.284, "30m": 0.269, "20m": -0.080, "17m": 0.468, "15m": 0.028, "12m": 0.226, "10m": -0.377},
		},
	},
	"QF22": {
		usual: chaseCoef{
			c0: -3.367, paths: 0.556, usual: 0.440, heard: 2.917, heardPaths: 0.336,
			region: map[string]float64{"EU": -2.543, "NA": -1.955, "SA": -0.168, "AF": 0.295, "AS": -0.523, "JA": -0.803, "OC": 1.647, "VK": 0.242, "KH6": 1.573, "CAR": 0.337, "AN": 1.898},
			band:   map[string]float64{"80m": -0.131, "40m": -0.520, "30m": 0.595, "20m": -0.595, "17m": 0.247, "15m": -0.293, "12m": 0.632, "10m": 0.064},
		},
		noUsual: chaseCoef{
			c0: -2.713, paths: 0.872, heard: 3.158, heardPaths: 0.410,
			region: map[string]float64{"EU": -2.001, "NA": -1.410, "SA": -0.430, "AF": 0.236, "AS": -0.011, "JA": -0.374, "OC": 1.205, "VK": 0.350, "KH6": 1.130, "CAR": -0.053, "AN": 1.358},
			band:   map[string]float64{"80m": -0.488, "40m": -0.442, "30m": 0.476, "20m": -0.365, "17m": 0.174, "15m": 0.056, "12m": 0.477, "10m": 0.112},
		},
	},
	"RF80": {
		usual: chaseCoef{
			c0: -3.517, paths: 0.564, usual: 0.471, heard: 3.042, heardPaths: 0.382,
			region: map[string]float64{"EU": -2.523, "NA": -1.743, "SA": 0.067, "AF": 0.169, "AS": -0.720, "JA": -1.016, "OC": 1.343, "VK": 0.495, "KH6": 1.722, "CAR": 0.368, "AN": 1.838},
			band:   map[string]float64{"80m": 0.025, "40m": -0.379, "30m": 0.648, "20m": -0.580, "17m": 0.394, "15m": -0.131, "12m": 0.482, "10m": -0.459},
		},
		noUsual: chaseCoef{
			c0: -2.910, paths: 0.939, heard: 3.287, heardPaths: 0.462,
			region: map[string]float64{"EU": -2.056, "NA": -1.271, "SA": 0.024, "AF": -0.005, "AS": -0.293, "JA": -0.627, "OC": 0.896, "VK": 0.782, "KH6": 1.300, "CAR": -0.048, "AN": 1.297},
			band:   map[string]float64{"80m": -0.257, "40m": -0.280, "30m": 0.573, "20m": -0.437, "17m": 0.347, "15m": 0.049, "12m": 0.438, "10m": -0.433},
		},
	},
	"KG33": {
		usual: chaseCoef{
			c0: -3.620, paths: 0.568, usual: 0.388, heard: 2.943, heardPaths: 0.367,
			region: map[string]float64{"EU": -1.868, "NA": -1.991, "SA": 0.205, "AF": 0.827, "AS": -0.340, "JA": -1.244, "OC": 0.962, "VK": -0.173, "KH6": 1.343, "CAR": 0.415, "AN": 1.864},
			band:   map[string]float64{"80m": -0.445, "40m": -0.148, "30m": 0.323, "20m": -0.287, "17m": 0.182, "15m": -0.173, "12m": 0.677, "10m": -0.129},
		},
		noUsual: chaseCoef{
			c0: -3.237, paths: 0.806, heard: 3.125, heardPaths: 0.412,
			region: map[string]float64{"EU": -1.379, "NA": -1.285, "SA": 0.378, "AF": 0.994, "AS": -0.152, "JA": -1.305, "OC": 0.509, "VK": -0.221, "KH6": 0.928, "CAR": 0.195, "AN": 1.338},
			band:   map[string]float64{"80m": -0.926, "40m": -0.237, "30m": 0.198, "20m": -0.244, "17m": 0.253, "15m": 0.137, "12m": 0.822, "10m": -0.004},
		},
	},
	"GG66": {
		usual: chaseCoef{
			c0: -2.712, paths: 0.545, usual: 0.317, heard: 0.974, heardPaths: 0.103,
			region: map[string]float64{"EU": -2.215, "NA": -2.109, "SA": 1.088, "AF": 0.617, "AS": -0.734, "JA": -1.439, "OC": 1.103, "VK": -0.427, "KH6": 1.427, "CAR": 0.807, "AN": 1.882},
			band:   map[string]float64{"80m": -0.394, "40m": -1.141, "30m": 1.201, "20m": -0.090, "17m": -0.504, "15m": 0.229, "12m": 0.726, "10m": -0.027},
		},
		noUsual: chaseCoef{
			c0: -2.168, paths: 0.745, heard: 1.132, heardPaths: 0.143,
			region: map[string]float64{"EU": -1.854, "NA": -1.564, "SA": 1.544, "AF": 0.648, "AS": -0.593, "JA": -1.311, "OC": 0.608, "VK": -0.491, "KH6": 1.004, "CAR": 0.651, "AN": 1.359},
			band:   map[string]float64{"80m": -0.718, "40m": -1.172, "30m": 0.911, "20m": -0.111, "17m": -0.600, "15m": 0.438, "12m": 0.845, "10m": 0.407},
		},
	},
	"MK82": {
		usual: chaseCoef{
			c0: -3.857, paths: 0.452, usual: 0.478, heard: 3.045, heardPaths: 0.218,
			region: map[string]float64{"EU": -2.044, "NA": -2.853, "SA": -0.038, "AF": 0.924, "AS": -0.296, "JA": -0.797, "OC": 1.240, "VK": 0.445, "KH6": 1.335, "CAR": 0.274, "AN": 1.812},
			band:   map[string]float64{"80m": -0.032, "40m": -0.358, "30m": 0.635, "20m": -0.484, "17m": 0.431, "15m": -0.198, "12m": 0.622, "10m": -0.616},
		},
		noUsual: chaseCoef{
			c0: -3.223, paths: 0.733, heard: 3.285, heardPaths: 0.301,
			region: map[string]float64{"EU": -1.244, "NA": -2.780, "SA": -0.045, "AF": 1.124, "AS": 0.381, "JA": -0.680, "OC": 0.737, "VK": 0.435, "KH6": 0.889, "CAR": -0.090, "AN": 1.275},
			band:   map[string]float64{"80m": -0.166, "40m": -0.214, "30m": 0.511, "20m": -0.408, "17m": 0.277, "15m": 0.008, "12m": 0.550, "10m": -0.558},
		},
	},
}
