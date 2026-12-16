package domain

import "math"

// Round1 rounds x to one decimal, halves away from zero.
func Round1(x float64) float64 {
	return math.Round(x*10) / 10
}

// Final is the one rule of a final grade (O-R9.1): the weighted mean, in
// percent, of the graded cells, renormalised over their own weights and
// rounded to one decimal. Missing and pending cells are left out, and so is
// a graded cell worth nothing. It is nil when no graded cell has a weight
// above 0. weights[i] is cells[i]'s column's weight. Bands are the web's.
func Final(cells []Cell, weights []int) *float64 {
	var sum float64
	var total int
	for i, c := range cells {
		if c.State != Graded || c.Ratio == nil || i >= len(weights) || weights[i] <= 0 {
			continue
		}
		sum += *c.Ratio * float64(weights[i])
		total += weights[i]
	}
	if total == 0 {
		return nil
	}
	out := Round1(100 * sum / float64(total))
	return &out
}
