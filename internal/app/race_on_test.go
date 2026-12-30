//go:build race

package app

// The race detector makes the database many times slower, so times say nothing there.
const timed = false
