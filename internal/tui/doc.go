// Package tui is cwdi's terminal UI. It is the only package that imports
// Bubble Tea, Lip Gloss and Bubbles (ADR 0008). Every AWS fetch runs as a
// command with its own cancellable context, and every string from AWS is
// sanitised before it is drawn (spec AC23).
package tui
