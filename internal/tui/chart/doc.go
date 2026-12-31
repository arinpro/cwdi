// Package chart draws the instance view's load chart as text: stacked
// series in Unicode block cells, missing points as gaps, and an optional
// horizontal line for the vCPU count (spec AC6, AC7, AC8, F5).
// Lines draws Telemetry's widgets as overlaid lines in Braille
// characters, two dots across and four down a cell (R3 spec T4, T25).
//
// It depends only on the standard library (ADR 0008) and never styles
// text: Plot reports which series owns each cell, and the caller colours
// it. Labels are the caller's too, so untrusted wait names never pass
// through here unsanitised.
package chart
