package main

import "math"

func unit(t float64) float64      { return math.Max(0, math.Min(1, t)) }
func easeOut(t float64) float64   { t = unit(t); return 1 - math.Pow(1-t, 3) }
func easeInOut(t float64) float64 { t = unit(t); return t * t * (3 - 2*t) }
