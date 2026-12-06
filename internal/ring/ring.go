// Package ring finds the shortest phase-closed circumference of a finite
// weaving draft and proofs it as a closed band.
//
// A flower band is woven as a loop: the finite chart is read through absolute
// coordinates that wrap at the chart tile boundaries. A lap closes the seam
// only when all three phase clocks return to their opening phase:
//
//   - the interlacement row sequence (组织),
//   - the weft color sequence (纬色),
//   - the shuttle side alternation (梭位), one crossing per pick.
//
// The shortest lap length is the least common multiple of the three clock
// periods. The second and later laps are compiled as one continuous plan, so
// the shed left by the previous lap is carried into the next one instead of
// resetting to all-down. No synthetic picks are appended to force the return:
// every pick is a genuine pick of the chart's own repeating sequence.
package ring

import (
	"fmt"

	"ribbonrelay/internal/draft"
	"ribbonrelay/internal/proof"
	"ribbonrelay/internal/weave"
)

const (
	// ShuttlePeriod is the shuttle phase period in picks: every pick carries
	// the shuttle from one selvedge to the opposite one, so the resting side
	// returns after an even number of picks.
	ShuttlePeriod = 2
	// DefaultLaps is the continuous plan length returned for a ring request:
	// the opening circle plus the stateful second circle the weaver asked for.
	DefaultLaps = 2
)

// Cycle is the shortest phase-closed lap of the draft.
type Cycle struct {
	// Length is the lap length in picks.
	Length int `json:"length"`
	// StructurePeriod is the shortest repeat of chart.rows (the 组织 clock).
	StructurePeriod int `json:"structure_period"`
	// WeftPeriod is the shortest repeat of chart.weft colors (the 纬色 clock).
	WeftPeriod int `json:"weft_period"`
	// ShuttlePeriod is always 2 (the 梭位 clock).
	ShuttlePeriod int `json:"shuttle_period"`
	// FirstPick is the absolute pick coordinate of the lap's first pick.
	FirstPick int `json:"first_pick"`
	// StartSide is the shuttle side before the lap's first pick.
	StartSide weave.Side `json:"start_side"`
	// SeamSide is the shuttle side before the next lap's first pick; because
	// Length is a multiple of ShuttlePeriod it equals StartSide.
	SeamSide weave.Side `json:"seam_side"`
}

// ConstantEnd describes a warp end that keeps one face for every pick of the
// whole circle: it never interlaces and forms a continuous float around the
// ring.
type ConstantEnd struct {
	End       int    `json:"end"`
	Face      string `json:"face"` // "front" (warp on face) or "back" (weft on face)
	WarpColor string `json:"warp_color"`
	Picks     int    `json:"picks"`
}

// Report is the complete ring answer: the cycle, the stateful continuous
// multi-lap plan, the independently rebuilt one-circle proof and the
// seam-aware float accounting.
type Report struct {
	Cycle Cycle `json:"cycle"`
	// Laps is the number of consecutive circles covered by Plan.
	Laps int `json:"laps"`
	// Job is the continuous job whose window spans all laps; it can be opened
	// directly as a work order.
	Job weave.Job `json:"job"`
	// Plan compiles Laps*Cycle.Length picks in one continuous stream, so the
	// raise/lower deltas of every later lap continue from the prior lap's
	// shed and the shuttle side carries across the seam.
	Plan weave.Plan `json:"plan"`
	// Rows are the actual rebuilt cells of the first circle (Cycle.Length
	// picks), produced by replaying Plan's first circle through proof.Loom.
	Rows []proof.Row `json:"rows"`
	// Differences compares the rebuilt circle against the target chart.
	Differences []proof.Difference `json:"differences"`
	// Floats are the over-limit longitudinal floats of the closed circle.
	// Runs crossing the seam are merged into a single record with unwrapped
	// coordinates and Seam=true. Constant-face ends are listed separately in
	// ConstantEnds.
	Floats []proof.Float `json:"floats"`
	// SeamFloats is the subset of Floats that cross the circle's seam.
	SeamFloats []proof.Float `json:"seam_floats"`
	// ConstantEnds lists warp ends that never change face over the circle.
	ConstantEnds []ConstantEnd `json:"constant_ends"`
	// EndPosition is the loom position after one circle: the exact shed and
	// shuttle side the second circle continues from.
	EndPosition proof.Position `json:"end_position"`
}

// FindCycle returns the shortest lap length that realigns the structure, weft
// color and shuttle phase clocks to the opening phase.
func FindCycle(c draft.Chart, firstPick int, start weave.Side) Cycle {
	structure := minWordPeriod(c.Rows)
	weft := minWordPeriod(c.Weft)
	length := lcm(lcm(structure, weft), ShuttlePeriod)
	seamSide := start
	if length%ShuttlePeriod != 0 {
		seamSide = start.Opposite()
	}
	return Cycle{
		Length:          length,
		StructurePeriod: structure,
		WeftPeriod:      weft,
		ShuttlePeriod:   ShuttlePeriod,
		FirstPick:       firstPick,
		StartSide:       start,
		SeamSide:        seamSide,
	}
}

// Analyze builds the shortest cycle for job and compiles a continuous plan of
// laps circles (0 falls back to DefaultLaps). The returned proof is evaluated
// on one closed circle with seam-spanning float runs merged.
func Analyze(job weave.Job, laps int) (Report, error) {
	if err := job.Validate(); err != nil {
		return Report{}, err
	}
	if laps == 0 {
		laps = DefaultLaps
	}
	if laps < 0 {
		return Report{}, fmt.Errorf("laps must be a positive number of circles")
	}
	cycle := FindCycle(job.Chart, job.Window.FirstPick, job.StartSide)
	totalPicks := cycle.Length * laps
	if totalPicks > draft.MaxPicks {
		return Report{}, fmt.Errorf("ring of %d circles needs %d picks but a draft window holds at most %d",
			laps, totalPicks, draft.MaxPicks)
	}

	continuous := job
	continuous.Window.Picks = totalPicks
	plan, err := weave.Compile(continuous)
	if err != nil {
		return Report{}, err
	}

	oneCircle := job
	oneCircle.Window.Picks = cycle.Length
	onePlan, err := weave.Compile(oneCircle)
	if err != nil {
		return Report{}, err
	}
	proofReport, err := proof.Inspect(oneCircle, onePlan)
	if err != nil {
		return Report{}, err
	}

	// Replay the first circle once more through a fresh loom to capture the
	// exact carried position at the seam.
	loom, err := proof.New(onePlan.Header, job.FloatLimit)
	if err != nil {
		return Report{}, err
	}
	for _, step := range onePlan.Steps {
		if _, _, err := loom.Apply(step); err != nil {
			return Report{}, err
		}
	}
	endPosition := loom.Position()

	floats, seamFloats, constants := circularFloats(proofReport.Rows, job, cycle)

	return Report{
		Cycle:        cycle,
		Laps:         laps,
		Job:          continuous,
		Plan:         plan,
		Rows:         proofReport.Rows,
		Differences:  proofReport.Differences,
		Floats:       floats,
		SeamFloats:   seamFloats,
		ConstantEnds: constants,
		EndPosition:  endPosition,
	}, nil
}

// circularFloats decomposes every warp end's face sequence around the closed
// circle into maximal runs. A run that wraps past the last pick into the
// first pick of the next circle is reported as one unwrapped Float marked
// Seam. Ends whose face never changes are returned as ConstantEnds and are not
// duplicated into Floats.
func circularFloats(rows []proof.Row, job weave.Job, cycle Cycle) ([]proof.Float, []proof.Float, []ConstantEnd) {
	length := cycle.Length
	left := job.Window.Left
	floats := make([]proof.Float, 0)
	seam := make([]proof.Float, 0)
	constants := make([]ConstantEnd, 0)

	for i := 0; i < job.Window.Width; i++ {
		end := left + i
		face := make([]bool, length)
		for t := 0; t < length; t++ {
			face[t] = rows[t].Cells[i].Raised
		}

		changes := 0
		for t := 0; t < length; t++ {
			if face[t] != face[(t+1)%length] {
				changes++
			}
		}
		if changes == 0 {
			name := "back"
			if face[0] {
				name = "front"
			}
			constants = append(constants, ConstantEnd{
				End:       end,
				Face:      name,
				WarpColor: job.Chart.WarpAt(end),
				Picks:     length,
			})
			continue
		}

		// Every cyclic run starts at an index whose predecessor has the
		// opposite face. Enumerate starts in ascending circle order.
		for s := 0; s < length; s++ {
			if face[s] == face[(s-1+length)%length] {
				continue
			}
			n := 1
			for n < length && face[(s+n)%length] == face[s] {
				n++
			}
			if n <= job.FloatLimit {
				continue
			}
			name := "back"
			if face[s] {
				name = "front"
			}
			crosses := s+n > length
			record := proof.Float{
				End:       end,
				FirstPick: cycle.FirstPick + s,
				LastPick:  cycle.FirstPick + s + n - 1,
				Face:      name,
				Open:      false,
				Seam:      crosses,
			}
			floats = append(floats, record)
			if crosses {
				seam = append(seam, record)
			}
		}
	}
	return floats, seam, constants
}

// minWordPeriod returns the shortest p dividing len(words) for which the word
// sequence repeats with period p, matching the chart's wrapping repeat.
func minWordPeriod(words []string) int {
	n := len(words)
	for p := 1; p <= n; p++ {
		if n%p != 0 {
			continue
		}
		ok := true
		for i := p; i < n; i++ {
			if words[i] != words[i-p] {
				ok = false
				break
			}
		}
		if ok {
			return p
		}
	}
	return n
}

func lcm(a, b int) int { return a / gcd(a, b) * b }

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}
