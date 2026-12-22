// Package domain knows where every cooler and display stands, who checked it
// last, and what is wrong with it.
package domain

import (
	"fmt"
	"math"
	"strings"
	"time"

	"zenvosoft.com/cooler-and-display-asset-tracker/internal/platform/store"
)

// Places where an asset can be. In transit and missing are places too: they
// are the answer to the question "where is it?".
const (
	AtDepot   = "depot"
	AtOutlet  = "outlet"
	InTransit = "transit"
	Missing   = "missing"
	Scrapped  = "scrapped"
)

// Places lists all places in the order of the pages.
var Places = []string{AtOutlet, AtDepot, InTransit, Missing, Scrapped}

// PlaceLabel is the wording shown to people.
func PlaceLabel(kind string) string {
	switch kind {
	case AtDepot:
		return "In a depot"
	case AtOutlet:
		return "In a shop"
	case InTransit:
		return "In transit"
	case Missing:
		return "Missing"
	}
	return "Scrapped"
}

// States of a move.
//
//	planned -> loaded -> done or failed (back where it came from)
//	planned -> cancelled
const (
	Planned   = "planned"
	Loaded    = "loaded"
	Done      = "done"
	Failed    = "failed"
	Cancelled = "cancelled"
)

// States of a repair: open -> working -> done, or cancelled before the end.
const (
	Open    = "open"
	Working = "working"
)

// Results of a check in a shop.
const (
	Seen      = "seen"
	Elsewhere = "elsewhere" // seen, but in another shop than on record
	NotFound  = "not found"
)

// Choices for the pages.
var (
	Kinds      = []string{"Cooler", "Freezer", "Rack or shelf", "Counter display", "Light sign", "Other"}
	Conditions = []string{"Good", "Used", "Damaged", "Not usable"}
	Problems   = []string{"Not cooling", "Noise", "Door or glass", "Light", "Water leak", "Lock or wheels", "Branding worn", "Preventive service", "Other"}
)

// Day is a calendar date such as 2026-03-01. Days compare as text.
type Day string

// Today is the date on the server.
func Today() Day { return DayOf(time.Now()) }

// DayOf is the local date of a moment. The zero time gives an empty day.
func DayOf(t time.Time) Day {
	if t.IsZero() {
		return ""
	}
	return Day(t.Local().Format(time.DateOnly))
}

// Time is noon of the day.
func (d Day) Time() time.Time {
	t, err := time.ParseInLocation(time.DateOnly, string(d), time.Local)
	if err != nil {
		return time.Time{}
	}
	return t.Add(12 * time.Hour)
}

// Text is the readable date.
func (d Day) Text() string {
	if d.Time().IsZero() {
		return "–"
	}
	return d.Time().Format("2 Jan 2006")
}

// Until counts the days from d to other.
func (d Day) Until(other Day) int {
	return int(math.Round(other.Time().Sub(d.Time()).Hours() / 24))
}

// Settings of the company.
type Settings struct {
	store.Meta
	Company    string  `json:"company"` // owner of the equipment, on labels and handover notes
	Contact    string  `json:"contact"`
	Currency   string  `json:"currency"`
	CheckDays  int     `json:"check_days"`  // an asset in a shop must be seen within this time
	OwnShare   float64 `json:"own_share"`   // % of own goods that is expected in it
	Terms      string  `json:"terms"`       // text on the handover note
	RepairDays int     `json:"repair_days"` // a repair takes too long after this time
}

// Type is a model of equipment.
type Type struct {
	store.Meta
	Code    string  `json:"code"`
	Name    string  `json:"name"`
	Kind    string  `json:"kind"`
	Life    int     `json:"life"`    // years of depreciation
	Service int     `json:"service"` // months between services, 0 = none
	Target  float64 `json:"target"`  // cases a month that one asset should sell
	MaxTemp float64 `json:"max_temp"`
	Cools   bool    `json:"cools"` // checks ask for the temperature
	Active  bool    `json:"active"`
}

// Label is the code and name together.
func (t Type) Label() string { return t.Code + " " + t.Name }

// Depot is a store room or a workshop.
type Depot struct {
	store.Meta
	Code     string `json:"code"`
	Name     string `json:"name"`
	Workshop bool   `json:"workshop"`
	Active   bool   `json:"active"`
}

// Outlet is a shop that holds equipment.
type Outlet struct {
	store.Meta
	Code    string `json:"code"`
	Name    string `json:"name"`
	Address string `json:"address"`
	Area    string `json:"area"`
	Contact string `json:"contact"` // personal data
	Phone   string `json:"phone"`   // personal data
	Closes  Day    `json:"closes"`  // the shop closes or changes hands on this day
	Active  bool   `json:"active"`
}

// Label is the code and name together.
func (o Outlet) Label() string { return o.Code + " " + o.Name }

// Asset is one piece of equipment.
type Asset struct {
	store.Meta
	Tag       string    `json:"tag"` // on the label
	TypeID    int64     `json:"type_id"`
	Serial    string    `json:"serial"`
	Bought    Day       `json:"bought"`
	Price     float64   `json:"price"`
	Place     string    `json:"place"`
	PlaceID   int64     `json:"place_id"` // depot, outlet, or the move for InTransit
	Since     time.Time `json:"since"`
	Condition string    `json:"condition"`
	SeenAt    time.Time `json:"seen_at"`  // last time somebody saw it where it is on record
	Serviced  Day       `json:"serviced"` // last service, or empty
	Note      string    `json:"note"`
}

// BookValue spreads the price evenly over the life of the asset, in whole cents.
//
//	value = price × (1 − days since purchase ÷ (life × 365.25)), at least 0
func (a Asset) BookValue(life int, today Day) float64 {
	if a.Place == Scrapped || a.Price <= 0 || a.Bought == "" || life <= 0 {
		return 0
	}
	age := math.Max(0, float64(a.Bought.Until(today)))
	return math.Round(math.Max(0, a.Price*(1-age/(float64(life)*365.25)))*100) / 100
}

// Stay is a time that an asset spent in one place.
type Stay struct {
	store.Meta
	AssetID int64     `json:"asset_id"`
	Place   string    `json:"place"`
	PlaceID int64     `json:"place_id"`
	From    time.Time `json:"from"`
	To      time.Time `json:"to"`  // zero while it lasts
	How     string    `json:"how"` // what brought it here
}

// Days is the length of a stay that lies between two moments, in days.
func (s Stay) Days(from, to time.Time) float64 {
	a, b := s.From, s.To
	if b.IsZero() || b.After(to) {
		b = to
	}
	if a.Before(from) {
		a = from
	}
	return math.Max(0, b.Sub(a).Hours()/24)
}

// Move brings an asset to a shop or a depot.
type Move struct {
	store.Meta
	AssetID   int64     `json:"asset_id"`
	From      string    `json:"from"`
	FromID    int64     `json:"from_id"`
	To        string    `json:"to"`
	ToID      int64     `json:"to_id"`
	On        Day       `json:"on"`
	Carrier   string    `json:"carrier"`
	Reason    string    `json:"reason"`
	Status    string    `json:"status"`
	By        string    `json:"by"`
	LoadedAt  time.Time `json:"loaded_at"`
	EndedAt   time.Time `json:"ended_at"`
	EndedBy   string    `json:"ended_by"`
	Receiver  string    `json:"receiver"`  // personal data
	Agreement string    `json:"agreement"` // number of the signed loan agreement
	Deposit   float64   `json:"deposit"`
	Condition string    `json:"condition"`
	Outcome   string    `json:"outcome"` // reason of a failure or cancellation
}

// Number is the number of the move.
func (m Move) Number() string { return fmt.Sprintf("MV-%05d", m.ID) }

// Running reports whether the move still has to be finished.
func (m Move) Running() bool { return m.Status == Planned || m.Status == Loaded }

// Late reports whether the day of an unfinished move has passed.
func (m Move) Late() bool { return m.Running() && m.On < Today() }

// Check is a visit to an asset.
type Check struct {
	store.Meta
	AssetID   int64   `json:"asset_id"`
	OutletID  int64   `json:"outlet_id"` // where the visitor was
	Result    string  `json:"result"`
	Working   bool    `json:"working"`
	HasTemp   bool    `json:"has_temp"`
	Temp      float64 `json:"temp"` // °C
	Warm      bool    `json:"warm"`
	HasOwn    bool    `json:"has_own"`
	Own       float64 `json:"own"` // % own goods
	Foreign   bool    `json:"foreign"`
	Condition string  `json:"condition"`
	Note      string  `json:"note"`
	By        string  `json:"by"`
	Pending   bool    `json:"pending"` // a manager must decide
	Decision  string  `json:"decision"`
	DecidedBy string  `json:"decided_by"`
}

// Repair is a fault or a service of an asset.
type Repair struct {
	store.Meta
	AssetID    int64     `json:"asset_id"`
	Problem    string    `json:"problem"`
	Detail     string    `json:"detail"`
	Urgent     bool      `json:"urgent"`
	Status     string    `json:"status"`
	By         string    `json:"by"`
	Technician string    `json:"technician"`
	StartedAt  time.Time `json:"started_at"`
	EndedAt    time.Time `json:"ended_at"`
	Cost       float64   `json:"cost"`
	Work       string    `json:"work"`
}

// Number is the number of the repair.
func (r Repair) Number() string { return fmt.Sprintf("RP-%05d", r.ID) }

// Running reports whether the repair is not finished.
func (r Repair) Running() bool { return r.Status == Open || r.Status == Working }

// Age is the time from the report to the end, or until now.
func (r Repair) Age() time.Duration {
	if r.Running() {
		return time.Since(r.CreatedAt)
	}
	return r.EndedAt.Sub(r.CreatedAt)
}

// Sale is what a shop sold in a month, in cases of your goods.
type Sale struct {
	store.Meta
	OutletID int64   `json:"outlet_id"`
	Month    string  `json:"month"` // 2026-03
	Cases    float64 `json:"cases"`
}

func same(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }

// CleanTag brings a scanned or typed tag into the form of the label. A Code 39
// scanner may send the start and stop signs too.
func CleanTag(v string) string {
	return strings.ToUpper(strings.Trim(strings.TrimSpace(v), "*"))
}

func validTag(v string) bool {
	return len(v) >= 2 && len(v) <= 16 && strings.Trim(v, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-") == ""
}
