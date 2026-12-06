package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"ribbonrelay/internal/ring"
	"ribbonrelay/internal/weave"
)

var errTrailingJSON = errors.New("body must contain one JSON value matching the request fields")

// ringRequest is the documented POST /v1/ring body, mirroring /v1/resize and
// /v1/finish: the finite draft plus the number of continuous circles to plan.
type ringRequest struct {
	Job  weave.Job `json:"job"`
	Laps int       `json:"laps"`
}

func ringHandler(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		badJSON(w, err)
		return
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "body must contain one JSON value matching the request fields"})
		return
	}

	var request ringRequest
	if err := decodeStrict(raw, &request); err == nil && request.Job.Chart.Rows != nil {
		result, analyzeErr := ring.Analyze(request.Job, request.Laps)
		respond(w, http.StatusOK, result, analyzeErr)
		return
	}

	// Accept a bare Job as well (same shape as POST /v1/compile), with an
	// optional top-level "laps" field.
	var bare struct {
		weave.Job
		Laps int `json:"laps"`
	}
	if err := decodeStrict(raw, &bare); err != nil {
		badJSON(w, err)
		return
	}
	result, analyzeErr := ring.Analyze(bare.Job, bare.Laps)
	respond(w, http.StatusOK, result, analyzeErr)
}

// decodeStrict decodes exactly one JSON value with unknown fields rejected,
// matching decode's contract for the ring endpoint's flexible body shapes.
func decodeStrict(raw []byte, destination any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); err != io.EOF {
		return errTrailingJSON
	}
	return nil
}
