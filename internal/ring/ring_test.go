package ring

import (
	"reflect"
	"testing"

	"ribbonrelay/internal/draft"
	"ribbonrelay/internal/proof"
	"ribbonrelay/internal/weave"
)

func sampleJob() weave.Job {
	return weave.Job{
		Chart: draft.Chart{
			Warp: []string{"indigo", "linen", "rust"},
			Weft: []string{"sand", "moss"},
			Rows: []string{"UUDD", "UUDD", "DDUU"},
		},
		Window:     draft.Window{Left: -1, Width: 5, FirstPick: 0, Picks: 4},
		StartSide:  weave.Right,
		FloatLimit: 1,
	}
}

func TestFindCycleSample(t *testing.T) {
	job := sampleJob()
	cycle := FindCycle(job.Chart, job.Window.FirstPick, job.StartSide)
	want := Cycle{
		Length:          6,
		StructurePeriod: 3,
		WeftPeriod:      2,
		ShuttlePeriod:   2,
		FirstPick:       0,
		StartSide:       weave.Right,
		SeamSide:        weave.Right,
	}
	if cycle != want {
		t.Fatalf("sample cycle = %+v, want %+v", cycle, want)
	}
}

func TestFindCycleShuttleParityNotSkipped(t *testing.T) {
	// Single weft color and an odd three-row structure would close the chart
	// clocks at 3 picks, but the shuttle is then on the opposite selvedge;
	// the ring must wait for the even parity: 6.
	chart := draft.Chart{
		Warp: []string{"a"}, Weft: []string{"w"},
		Rows: []string{"U", "D", "U"},
	}
	cycle := FindCycle(chart, 0, weave.Left)
	if cycle.Length != 6 || cycle.StructurePeriod != 3 || cycle.WeftPeriod != 1 ||
		cycle.SeamSide != weave.Left {
		t.Fatalf("parity cycle = %+v", cycle)
	}

	// A one-row, one-color draft only needs the shuttle parity: 2 picks.
	trivial := FindCycle(draft.Chart{
		Warp: []string{"a"}, Weft: []string{"w"}, Rows: []string{"UD"},
	}, -4, weave.Right)
	if trivial.Length != 2 || trivial.SeamSide != weave.Right {
		t.Fatalf("trivial cycle = %+v", trivial)
	}
}

func TestAnalyzeSampleContinuesFromCarriedShed(t *testing.T) {
	report, err := Analyze(sampleJob(), 2)
	if err != nil {
		t.Fatal(err)
	}
	if report.Cycle.Length != 6 || report.Laps != 2 {
		t.Fatalf("unexpected report header: %+v", report.Cycle)
	}
	if len(report.Plan.Steps) != 12 {
		t.Fatalf("expected 12 continuous steps, got %d", len(report.Plan.Steps))
	}
	if len(report.Rows) != 6 || len(report.Differences) != 0 {
		t.Fatalf("one-circle proof rows=%d differences=%d", len(report.Rows), len(report.Differences))
	}

	// End of the first circle (pick 5 uses row DDUU): ends -1, 2, 3 are up.
	wantEnd := proof.Position{NextPick: 6, Side: weave.Right, Raised: []int{-1, 2, 3}}
	if !reflect.DeepEqual(report.EndPosition, wantEnd) {
		t.Fatalf("end position = %+v, want %+v", report.EndPosition, wantEnd)
	}

	// The second circle's first pick is absolute pick 6 (row UUDD, weft sand,
	// shuttle from the right). It must move the carried shed {-1,2,3} to
	// the opening shed {0,1}: raise 0,1 and lower -1,2,3 — the stateful
	// continuation a fresh compile would have missed.
	secondOpening := report.Plan.Steps[6]
	wantStep := weave.Step{
		Pick: 6, Raise: []int{0, 1}, Lower: []int{-1, 2, 3},
		From: weave.Right, To: weave.Left, Weft: "sand",
	}
	if !reflect.DeepEqual(secondOpening, wantStep) {
		t.Fatalf("second lap opening = %+v, want %+v", secondOpening, wantStep)
	}

	// The very first step still starts from the loom's all-down initial shed.
	first := report.Plan.Steps[0]
	if first.Pick != 0 || !reflect.DeepEqual(first.Raise, []int{0, 1}) ||
		len(first.Lower) != 0 || first.From != weave.Right || first.Weft != "sand" {
		t.Fatalf("unexpected first step: %+v", first)
	}

	// Every emitted step must be replayable by the independent proof loom.
	loom, err := proof.New(report.Plan.Header, sampleJob().FloatLimit)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range report.Plan.Steps {
		if _, _, err := loom.Apply(step); err != nil {
			t.Fatalf("continuous plan rejected at pick %d: %v", step.Pick, err)
		}
	}
}

func TestAnalyzeSampleCircularFloats(t *testing.T) {
	report, err := Analyze(sampleJob(), 1)
	if err != nil {
		t.Fatal(err)
	}
	// Over the 6-pick circle every end changes face at the seam (the join
	// sits between DDUU and UUDD), so nothing crosses the seam here and no
	// end is constant. The eight over-limit runs are the ordinary runs.
	if len(report.SeamFloats) != 0 || len(report.ConstantEnds) != 0 {
		t.Fatalf("sample should have no seam/constant records: seam=%+v constant=%+v",
			report.SeamFloats, report.ConstantEnds)
	}
	wantFloats := []proof.Float{
		{End: -1, FirstPick: 0, LastPick: 1, Face: "back"},
		{End: -1, FirstPick: 3, LastPick: 4, Face: "back"},
		{End: 0, FirstPick: 0, LastPick: 1, Face: "front"},
		{End: 0, FirstPick: 3, LastPick: 4, Face: "front"},
		{End: 1, FirstPick: 0, LastPick: 1, Face: "front"},
		{End: 1, FirstPick: 3, LastPick: 4, Face: "front"},
		{End: 2, FirstPick: 0, LastPick: 1, Face: "back"},
		{End: 2, FirstPick: 3, LastPick: 4, Face: "back"},
		{End: 3, FirstPick: 0, LastPick: 1, Face: "back"},
		{End: 3, FirstPick: 3, LastPick: 4, Face: "back"},
	}
	if !reflect.DeepEqual(report.Floats, wantFloats) {
		t.Fatalf("floats = %+v\nwant %+v", report.Floats, wantFloats)
	}
}

// seamJob crafts a circle where end 0 is raised on every pick (a whole-circle
// constant warp) and end 1 has a front float wrapping the seam.
func seamJob() weave.Job {
	return weave.Job{
		Chart: draft.Chart{
			Warp: []string{"warp-a", "warp-b"},
			Weft: []string{"weft"},
			Rows: []string{"UU", "UD", "UU"},
		},
		Window:     draft.Window{Left: 0, Width: 2, FirstPick: 0, Picks: 3},
		StartSide:  weave.Right,
		FloatLimit: 1,
	}
}

func TestCircularProofMergesSeamFloatAndFlagsConstantEnd(t *testing.T) {
	job := seamJob()
	report, err := Analyze(job, 1)
	if err != nil {
		t.Fatal(err)
	}
	if report.Cycle.Length != 6 {
		t.Fatalf("cycle length = %d, want 6", report.Cycle.Length)
	}

	wantConstants := []ConstantEnd{{End: 0, Face: "front", WarpColor: "warp-a", Picks: 6}}
	if !reflect.DeepEqual(report.ConstantEnds, wantConstants) {
		t.Fatalf("constant ends = %+v, want %+v", report.ConstantEnds, wantConstants)
	}

	// End 1 face sequence over the six picks is U,D,U,U,D,U. The final U
	// (pick 5) joins the opening U (pick 0): one merged seam run of length 2
	// with unwrapped coordinates 5..6, plus the internal UU run at 2..3.
	wantSeam := []proof.Float{{
		End: 1, FirstPick: 5, LastPick: 6, Face: "front", Seam: true,
	}}
	if !reflect.DeepEqual(report.SeamFloats, wantSeam) {
		t.Fatalf("seam floats = %+v, want %+v", report.SeamFloats, wantSeam)
	}
	wantFloats := []proof.Float{
		{End: 1, FirstPick: 2, LastPick: 3, Face: "front"},
		{End: 1, FirstPick: 5, LastPick: 6, Face: "front", Seam: true},
	}
	if !reflect.DeepEqual(report.Floats, wantFloats) {
		t.Fatalf("merged floats = %+v, want %+v", report.Floats, wantFloats)
	}

	// The merged seam run must not appear as two split records at 5 and 0.
	for _, f := range report.Floats {
		if f.End == 1 && ((f.FirstPick == 5 && f.LastPick == 5) ||
			(f.FirstPick == 0 && f.LastPick == 0)) {
			t.Fatalf("seam run was not merged: %+v", f)
		}
	}
}

func TestAnalyzeRejectsOversizedRing(t *testing.T) {
	job := seamJob()
	// Cycle length 6; 90 laps would need 540 picks > draft.MaxPicks.
	if _, err := Analyze(job, 90); err == nil {
		t.Fatal("expected oversized ring to be rejected")
	}
	if _, err := Analyze(job, -1); err == nil {
		t.Fatal("expected negative laps to be rejected")
	}
	bad := sampleJob()
	bad.StartSide = "top"
	if _, err := Analyze(bad, 1); err == nil {
		t.Fatal("expected invalid job to be rejected")
	}
}

func TestMinWordPeriod(t *testing.T) {
	cases := []struct {
		words []string
		want  int
	}{
		{[]string{"sand", "moss"}, 2},
		{[]string{"UUDD", "UUDD", "DDUU"}, 3},
		{[]string{"U", "U", "U"}, 1},
		{[]string{"ab", "ab", "ab", "cd"}, 4},
		{[]string{"a", "b", "a", "b"}, 2},
	}
	for _, tc := range cases {
		if got := minWordPeriod(tc.words); got != tc.want {
			t.Errorf("minWordPeriod(%v) = %d, want %d", tc.words, got, tc.want)
		}
	}
}
