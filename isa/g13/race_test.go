//go:build race

package g13

// raceEnabled reports that the race detector is on. Under it, sync.Pool.Put
// drops one item in four at random (runtime/pool.go), so the next Get
// allocates: an allocation count is then a coin toss, not a measurement.
const raceEnabled = true
