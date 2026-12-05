package routing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"
)

// The parts of MOTIS's API we read. The engine's own API marks some fields required; a response missing
// them is reported as an engine failure (see complete), others read as zero values.

type motisPlan struct {
	Itineraries []motisItinerary `json:"itineraries"`
	Direct      []motisItinerary `json:"direct"`
}

func (p *motisPlan) complete() bool {
	for _, list := range [][]motisItinerary{p.Itineraries, p.Direct} {
		for _, it := range list {
			if it.StartTime.IsZero() || it.EndTime.IsZero() || it.Legs == nil {
				return false
			}
			for _, leg := range it.Legs {
				if leg.StartTime.IsZero() || leg.EndTime.IsZero() {
					return false
				}
			}
		}
	}
	return true
}

type motisItinerary struct {
	Duration  int        `json:"duration"`
	StartTime time.Time  `json:"startTime"`
	EndTime   time.Time  `json:"endTime"`
	Transfers int        `json:"transfers"`
	Legs      []motisLeg `json:"legs"`
}

type motisLeg struct {
	Mode               string        `json:"mode"`
	From               motisPlace    `json:"from"`
	To                 motisPlace    `json:"to"`
	Duration           int           `json:"duration"`
	StartTime          time.Time     `json:"startTime"`
	EndTime            time.Time     `json:"endTime"`
	LegGeometry        motisPolyline `json:"legGeometry"`
	Distance           *float64      `json:"distance"`
	RouteID            string        `json:"routeId"`
	RouteShortName     string        `json:"routeShortName"`
	RouteLongName      string        `json:"routeLongName"`
	Headsign           string        `json:"headsign"`
	AgencyName         string        `json:"agencyName"`
	IntermediateStops  []motisPlace  `json:"intermediateStops"`
	RealTime           bool          `json:"realTime"`
	ScheduledStartTime *time.Time    `json:"scheduledStartTime"`
	ScheduledEndTime   *time.Time    `json:"scheduledEndTime"`
	Cancelled          bool          `json:"cancelled"`
	Alerts             []motisAlert  `json:"alerts"`
}

type motisPlace struct {
	Name      string     `json:"name"`
	Lat       float64    `json:"lat"`
	Lon       float64    `json:"lon"`
	StopID    string     `json:"stopId"`
	Arrival   *time.Time `json:"arrival"`
	Departure *time.Time `json:"departure"`
}

type motisPolyline struct {
	Points    string `json:"points"`
	Precision int    `json:"precision"`
}

type motisAlert struct {
	HeaderText      string `json:"headerText"`
	DescriptionText string `json:"descriptionText"`
}

type motisMatch struct {
	Type        string      `json:"type"`
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Lat         float64     `json:"lat"`
	Lon         float64     `json:"lon"`
	HouseNumber string      `json:"houseNumber"`
	Areas       []motisArea `json:"areas"`
	Modes       []string    `json:"modes"`
}

type motisArea struct {
	Name    string `json:"name"`
	Default bool   `json:"default"`
}

type motisInitialMap struct {
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
	Zoom float64 `json:"zoom"`
}

// errNull is an engine answer of JSON null, which the engine uses for "no answer".
var errNull = errors.New("engine answered null")

type engineStatus int

func (s engineStatus) Error() string { return fmt.Sprintf("engine answered %d", int(s)) }

// fetch GETs rawURL and decodes the answer into a T. A JSON null is errNull.
func fetch[T any](ctx context.Context, client *http.Client, rawURL string) (*T, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, engineStatus(resp.StatusCode)
	}
	var v *T
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		return nil, err
	}
	if v == nil {
		return nil, errNull
	}
	return v, nil
}

// engineCause drops the URL that a transport error carries, so logs show the engine's host and the cause only.
func engineCause(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// newEngineClient keeps no connections: a copy that died while a connection sat idle would hang the next request.
func newEngineClient() *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: retryConnection{next: &http.Transport{
			DisableKeepAlives: true,
			DialContext:       (&net.Dialer{Timeout: 2 * time.Second}).DialContext,
		}},
	}
}

// retryConnection tries a GET once more when its connection failed. Engines are only read from, so this is safe.
type retryConnection struct{ next http.RoundTripper }

func (r retryConnection) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := r.next.RoundTrip(req)
	if err != nil && req.Method == http.MethodGet && req.Context().Err() == nil {
		return r.next.RoundTrip(req)
	}
	return resp, err
}
