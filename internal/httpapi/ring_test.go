package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"ribbonrelay/internal/httpapi"
	"ribbonrelay/internal/ring"
	"ribbonrelay/internal/weave"
	"ribbonrelay/internal/workroom"
)

func TestRingHTTP(t *testing.T) {
	server := httptest.NewServer(httpapi.New(workroom.New()))
	t.Cleanup(server.Close)

	var band weave.Job
	readSample(t, "band.json", &band)

	// Documented wrapped contract: {job, laps}.
	var report ring.Report
	send(t, server, http.MethodPost, "/v1/ring", map[string]any{
		"job":  band,
		"laps": 2,
	}, http.StatusOK, &report)
	if report.Cycle.Length != 6 || report.Cycle.StructurePeriod != 3 ||
		report.Cycle.WeftPeriod != 2 || report.Cycle.ShuttlePeriod != 2 ||
		report.Cycle.SeamSide != weave.Right {
		t.Fatalf("wrong sample cycle: %+v", report.Cycle)
	}
	if report.Laps != 2 || len(report.Plan.Steps) != 12 || len(report.Rows) != 6 {
		t.Fatalf("wrong ring plan shape: laps=%d steps=%d rows=%d",
			report.Laps, len(report.Plan.Steps), len(report.Rows))
	}
	secondOpening := report.Plan.Steps[6]
	if secondOpening.Pick != 6 || !equalInts(secondOpening.Raise, []int{0, 1}) ||
		!equalInts(secondOpening.Lower, []int{-1, 2, 3}) || secondOpening.From != weave.Right {
		t.Fatalf("second lap does not continue the carried shed: %+v", secondOpening)
	}
	if len(report.Differences) != 0 || len(report.ConstantEnds) != 0 || len(report.SeamFloats) != 0 {
		t.Fatalf("unexpected sample proof: diffs=%d constants=%+v seam=%+v",
			len(report.Differences), report.ConstantEnds, report.SeamFloats)
	}
	if report.EndPosition.NextPick != 6 || !equalInts(report.EndPosition.Raised, []int{-1, 2, 3}) {
		t.Fatalf("wrong carried position: %+v", report.EndPosition)
	}

	// The returned continuous job is directly openable as a work order.
	var status workroom.Status
	send(t, server, http.MethodPost, "/v1/orders", report.Job, http.StatusCreated, &status)
	if status.Total != 12 || status.Position.Side != weave.Right {
		t.Fatalf("ring job did not open as a 12-pick order: %+v", status)
	}

	// Bare Job body (same shape as /v1/compile) and the /v1/circle alias.
	var bare ring.Report
	send(t, server, http.MethodPost, "/v1/circle", band, http.StatusOK, &bare)
	if bare.Cycle.Length != 6 || bare.Laps != 2 {
		t.Fatalf("bare/alias ring call failed: %+v", bare.Cycle)
	}

	// Invalid draft is a 422, not a 500.
	send(t, server, http.MethodPost, "/v1/ring", map[string]any{
		"job": map[string]any{
			"chart": map[string]any{
				"warp": []string{"a"}, "weft": []string{"w"}, "rows": []string{"X"},
			},
			"window":      map[string]any{"left": 0, "width": 1, "first_pick": 0, "picks": 1},
			"start_side":  "right",
			"float_limit": 1,
		},
	}, http.StatusUnprocessableEntity, nil)

	// Unknown fields stay a 400 under the strict contract.
	send(t, server, http.MethodPost, "/v1/ring", map[string]any{
		"job": band, "laps": 1, "bogus": true,
	}, http.StatusBadRequest, nil)
}

func TestRingHTTPSeamAndConstants(t *testing.T) {
	server := httptest.NewServer(httpapi.New(workroom.New()))
	t.Cleanup(server.Close)
	body := map[string]any{
		"job": map[string]any{
			"chart": map[string]any{
				"warp": []string{"warp-a", "warp-b"},
				"weft": []string{"weft"},
				"rows": []string{"UU", "UD", "UU"},
			},
			"window":      map[string]any{"left": 0, "width": 2, "first_pick": 0, "picks": 3},
			"start_side":  "right",
			"float_limit": 1,
		},
		"laps": 1,
	}
	var report ring.Report
	send(t, server, http.MethodPost, "/v1/ring", body, http.StatusOK, &report)
	if report.Cycle.Length != 6 {
		t.Fatalf("cycle = %d", report.Cycle.Length)
	}
	if len(report.ConstantEnds) != 1 || report.ConstantEnds[0].End != 0 ||
		report.ConstantEnds[0].Face != "front" {
		t.Fatalf("constant ends: %+v", report.ConstantEnds)
	}
	if len(report.SeamFloats) != 1 || report.SeamFloats[0].End != 1 ||
		report.SeamFloats[0].FirstPick != 5 || report.SeamFloats[0].LastPick != 6 ||
		!report.SeamFloats[0].Seam {
		t.Fatalf("seam floats: %+v", report.SeamFloats)
	}

	raw := postRaw(t, server, "/v1/ring", body)
	var wire map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	cycle := wire["cycle"].(map[string]any)
	if cycle["length"].(float64) != 6 || cycle["structure_period"].(float64) != 3 {
		t.Fatalf("unexpected cycle wire: %+v", cycle)
	}
	seam := wire["seam_floats"].([]any)[0].(map[string]any)
	if seam["seam"] != true || seam["first_pick"].(float64) != 5 || seam["last_pick"].(float64) != 6 {
		t.Fatalf("unexpected seam wire: %+v", seam)
	}
}

func postRaw(t *testing.T, server *httptest.Server, path string, body any) []byte {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.Client().Post(server.URL+path, "application/json", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: status %d body %s", path, resp.StatusCode, raw)
	}
	return raw
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
