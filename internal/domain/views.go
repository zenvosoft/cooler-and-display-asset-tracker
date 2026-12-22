package domain

import (
	"math"
	"sort"
	"strings"
	"time"

	"zenvosoft.com/cooler-and-display-asset-tracker/internal/platform/audit"
	"zenvosoft.com/cooler-and-display-asset-tracker/internal/platform/fault"
	"zenvosoft.com/cooler-and-display-asset-tracker/internal/platform/store"
)

// AssetRow is an asset with everything the lists show about it.
type AssetRow struct {
	Asset
	Type    Type
	Where   string // name of the place
	Area    string
	Closes  Day     // the shop closes on this day
	Move    Move    // unfinished move, if ID is not zero
	Repair  Repair  // oldest unfinished repair, if ID is not zero
	Finding bool    // a check waits for a decision
	Value   float64 // book value today
	Due     Day     // next check, only in shops
	Service Day     // next service
}

// CheckLate reports whether the next check is overdue.
func (r AssetRow) CheckLate() bool { return r.Due != "" && r.Due < Today() }

// ServiceLate reports whether the next service is overdue.
func (r AssetRow) ServiceLate() bool { return r.Service != "" && r.Service < Today() }

// nextCheck is the last day somebody saw the asset, or the day it came to the
// shop, plus the number of days between checks.
func nextCheck(a Asset, days int) Day {
	if a.Place != AtOutlet || days <= 0 {
		return ""
	}
	last := a.Since
	if a.SeenAt.After(last) {
		last = a.SeenAt
	}
	return DayOf(last.AddDate(0, 0, days))
}

// nextService counts the months from the last service, or from the purchase,
// or from the first record when neither is known.
func nextService(a Asset, months int) Day {
	if months <= 0 || a.Place == Scrapped || a.Place == Missing {
		return ""
	}
	last := a.Serviced
	if last == "" {
		last = a.Bought
	}
	if last == "" {
		last = DayOf(a.CreatedAt)
	}
	return DayOf(last.Time().AddDate(0, months, 0))
}

// index holds what every list needs, so that a list reads each table once.
type index struct {
	cfg     Settings
	types   map[int64]Type
	depots  map[int64]Depot
	outlets map[int64]Outlet
	moves   map[int64]Move // all moves by ID
	running map[int64]Move // unfinished move by asset
	repairs map[int64]Repair
	pending map[int64]bool
}

func (s *Service) index(tx *store.Tx) index {
	x := index{s.config(tx), map[int64]Type{}, map[int64]Depot{}, map[int64]Outlet{}, map[int64]Move{}, map[int64]Move{}, map[int64]Repair{}, map[int64]bool{}}
	for _, v := range s.types.List(tx, nil) {
		x.types[v.ID] = v
	}
	for _, v := range s.depots.List(tx, nil) {
		x.depots[v.ID] = v
	}
	for _, v := range s.outlets.List(tx, nil) {
		x.outlets[v.ID] = v
	}
	for _, v := range s.moves.List(tx, nil) {
		x.moves[v.ID] = v
		if v.Running() {
			x.running[v.AssetID] = v
		}
	}
	for _, v := range s.repairs.List(tx, func(r Repair) bool { return r.Running() }) {
		if old, ok := x.repairs[v.AssetID]; !ok || v.ID < old.ID {
			x.repairs[v.AssetID] = v
		}
	}
	for _, v := range s.checks.List(tx, func(c Check) bool { return c.Pending }) {
		x.pending[v.AssetID] = true
	}
	return x
}

func (x index) name(place string, id int64) string {
	switch place {
	case AtDepot:
		return x.depots[id].Code + " " + x.depots[id].Name
	case AtOutlet:
		return x.outlets[id].Label()
	case InTransit:
		m := x.moves[id]
		return "On the way to " + x.name(m.To, m.ToID)
	}
	return PlaceLabel(place)
}

func (x index) row(a Asset) AssetRow {
	t := x.types[a.TypeID]
	r := AssetRow{Asset: a, Type: t, Where: x.name(a.Place, a.PlaceID), Move: x.running[a.ID], Repair: x.repairs[a.ID], Finding: x.pending[a.ID],
		Value: a.BookValue(t.Life, Today()), Due: nextCheck(a, x.cfg.CheckDays), Service: nextService(a, t.Service)}
	if a.Place == AtOutlet {
		r.Area, r.Closes = x.outlets[a.PlaceID].Area, x.outlets[a.PlaceID].Closes
	}
	return r
}

// Filter selects assets.
type Filter struct {
	Q, Place, Area, Only string
	TypeID, DepotID      int64
}

// Filters for the assets that need work.
const (
	OnlyCheck   = "check"
	OnlyService = "service"
	OnlyRepair  = "repair"
	OnlyClosing = "closing"
)

func (f Filter) match(r AssetRow) bool {
	if f.Place == "" && r.Place == Scrapped && f.Q == "" {
		return false
	}
	if (f.Place != "" && r.Place != f.Place) || (f.TypeID != 0 && r.TypeID != f.TypeID) || (f.Area != "" && r.Area != f.Area) {
		return false
	}
	if f.DepotID != 0 && (r.Place != AtDepot || r.PlaceID != f.DepotID) {
		return false
	}
	switch f.Only {
	case OnlyCheck:
		if !r.CheckLate() {
			return false
		}
	case OnlyService:
		if !r.ServiceLate() {
			return false
		}
	case OnlyRepair:
		if r.Repair.ID == 0 {
			return false
		}
	case OnlyClosing:
		if r.Closes == "" {
			return false
		}
	}
	return contains(f.Q, r.Tag, r.Serial, r.Type.Label(), r.Where)
}

func contains(q string, in ...string) bool {
	q = strings.ToLower(strings.TrimSpace(q))
	return q == "" || strings.Contains(strings.ToLower(strings.Join(in, "\n")), q)
}

// Assets lists assets by tag, with the areas for the filter.
func (s *Service) Assets(f Filter) (out []AssetRow, areas []string, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		x := s.index(tx)
		seen := map[string]bool{}
		for _, o := range x.outlets {
			if o.Area != "" && !seen[o.Area] {
				seen[o.Area] = true
				areas = append(areas, o.Area)
			}
		}
		for _, a := range s.assets.List(tx, nil) {
			if r := x.row(a); f.match(r) {
				out = append(out, r)
			}
		}
		return nil
	})
	sort.Strings(areas)
	sort.Slice(out, func(i, j int) bool { return out[i].Tag < out[j].Tag })
	return out, areas, err
}

// ByTag finds an asset by its tag.
func (s *Service) ByTag(tag string) (out AssetRow, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		a, ok := s.assets.First(tx, func(a Asset) bool { return a.Tag == CleanTag(tag) })
		if !ok {
			return fault.Invalid("tag", "There is no asset with the tag %s.", CleanTag(tag))
		}
		out = s.index(tx).row(a)
		return nil
	})
	return out, err
}

// StayRow is a stay with the name of the place.
type StayRow struct {
	Stay
	Where string
}

// Length is the number of days until the end of the stay or until now.
func (s StayRow) Length() float64 { return math.Floor(s.Days(s.From, time.Now())) }

// MoveRow is a move with names.
type MoveRow struct {
	Move
	Asset    Asset
	Type     Type
	FromName string
	ToName   string
}

// CheckRow is a check with names.
type CheckRow struct {
	Check
	Asset Asset
	Shop  string
	Where string // place on record now
}

// RepairRow is a repair with names.
type RepairRow struct {
	Repair
	Asset Asset
	Type  Type
	Where string
	Late  bool
}

func (x index) move(m Move, a Asset) MoveRow {
	return MoveRow{m, a, x.types[a.TypeID], x.name(m.From, m.FromID), x.name(m.To, m.ToID)}
}

func (x index) check(c Check, a Asset) CheckRow {
	return CheckRow{c, a, x.outlets[c.OutletID].Label(), x.name(a.Place, a.PlaceID)}
}

func (x index) repair(r Repair, a Asset) RepairRow {
	return RepairRow{r, a, x.types[a.TypeID], x.name(a.Place, a.PlaceID), r.Running() && r.Age().Hours() > float64(x.cfg.RepairDays)*24}
}

// newest sorts by falling ID.
func newest[T any](list []T, id func(T) int64) []T {
	sort.Slice(list, func(i, j int) bool { return id(list[i]) > id(list[j]) })
	return list
}

// AssetView is the page of an asset.
type AssetView struct {
	AssetRow
	Settings   Settings
	Stays      []StayRow
	Moves      []MoveRow
	Checks     []CheckRow
	Repairs    []RepairRow
	RepairCost float64
	History    []audit.Entry
}

// AssetDetail loads one asset with its whole life.
func (s *Service) AssetDetail(id int64) (v AssetView, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		a, err := s.assets.Get(tx, id)
		if err != nil {
			return err
		}
		x := s.index(tx)
		v.AssetRow, v.Settings = x.row(a), x.cfg
		for _, st := range s.stays.List(tx, func(o Stay) bool { return o.AssetID == id }) {
			v.Stays = append(v.Stays, StayRow{st, x.name(st.Place, st.PlaceID)})
		}
		for _, m := range s.moves.List(tx, func(o Move) bool { return o.AssetID == id }) {
			v.Moves = append(v.Moves, x.move(m, a))
		}
		for _, c := range s.checks.List(tx, func(o Check) bool { return o.AssetID == id }) {
			v.Checks = append(v.Checks, x.check(c, a))
		}
		for _, r := range s.repairs.List(tx, func(o Repair) bool { return o.AssetID == id }) {
			v.Repairs = append(v.Repairs, x.repair(r, a))
			v.RepairCost += r.Cost
		}
		v.History = s.log.For(tx, "asset", id)
		return nil
	})
	newest(v.Stays, func(r StayRow) int64 { return r.ID })
	newest(v.Moves, func(r MoveRow) int64 { return r.ID })
	newest(v.Checks, func(r CheckRow) int64 { return r.ID })
	newest(v.Repairs, func(r RepairRow) int64 { return r.ID })
	return v, err
}

// Use compares what a shop sells with what its equipment should sell.
type Use struct {
	Outlet  Outlet
	Assets  int
	Value   float64
	Target  float64 // cases a month, sum over the assets in the shop
	Average float64 // cases a month
	Months  int     // months with a number
	Percent float64 // average ÷ target × 100
	Known   bool    // both numbers exist
}

// Weak reports whether a shop sells less than half of the target.
func (u Use) Weak() bool { return u.Known && u.Percent < 50 }

// average takes the three full months before this one. Months without a number
// do not count: a missing report is not a zero.
func average(sales []Sale, now time.Time) (avg float64, months int) {
	first := time.Date(now.Year(), now.Month(), 1, 12, 0, 0, 0, time.Local)
	for i := 1; i <= 3; i++ {
		month := first.AddDate(0, -i, 0).Format("2006-01")
		for _, x := range sales {
			if x.Month == month {
				avg += x.Cases
				months++
			}
		}
	}
	if months > 0 {
		avg /= float64(months)
	}
	return avg, months
}

func (s *Service) uses(tx *store.Tx, x index) []Use {
	byShop := map[int64]*Use{}
	for id, o := range x.outlets {
		byShop[id] = &Use{Outlet: o}
	}
	for _, a := range s.assets.List(tx, func(a Asset) bool { return a.Place == AtOutlet }) {
		u, t := byShop[a.PlaceID], x.types[a.TypeID]
		u.Assets++
		u.Target += t.Target
		u.Value += a.BookValue(t.Life, Today())
	}
	sales := map[int64][]Sale{}
	for _, v := range s.sales.List(tx, nil) {
		sales[v.OutletID] = append(sales[v.OutletID], v)
	}
	out := make([]Use, 0, len(byShop))
	for id, u := range byShop {
		u.Average, u.Months = average(sales[id], time.Now())
		if u.Known = u.Months > 0 && u.Target > 0; u.Known {
			u.Percent = u.Average / u.Target * 100
		}
		out = append(out, *u)
	}
	return out
}

// Outlets lists shops by code, with their equipment.
func (s *Service) Outlets(q, area string, all, holding bool) (out []Use, areas []string, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		seen := map[string]bool{}
		for _, u := range s.uses(tx, s.index(tx)) {
			o := u.Outlet
			if o.Area != "" && !seen[o.Area] {
				seen[o.Area] = true
				areas = append(areas, o.Area)
			}
			if (o.Active || all) && (area == "" || o.Area == area) && (!holding || u.Assets > 0) && contains(q, o.Code, o.Name, o.Address) {
				out = append(out, u)
			}
		}
		return nil
	})
	sort.Strings(areas)
	sort.Slice(out, func(i, j int) bool { return out[i].Outlet.Code < out[j].Outlet.Code })
	return out, areas, err
}

// Weakest lists the shops with equipment, those with the poorest use first and
// those without numbers last.
func (s *Service) Weakest() (out []Use, err error) {
	if out, _, err = s.Outlets("", "", false, true); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Known != out[j].Known {
			return out[i].Known
		}
		return out[i].Percent < out[j].Percent
	})
	return out, nil
}

// OutletView is the page of a shop.
type OutletView struct {
	Use
	Settings Settings
	Assets   []AssetRow
	Moves    []MoveRow // unfinished, to and from the shop
	Checks   []CheckRow
	Sales    []Sale
	Before   []StayRow // assets that were here
	Tags     map[int64]string
	History  []audit.Entry
}

// OutletDetail loads a shop.
func (s *Service) OutletDetail(id int64) (v OutletView, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		if _, err := s.outlets.Get(tx, id); err != nil {
			return err
		}
		x := s.index(tx)
		v.Settings, v.Tags = x.cfg, map[int64]string{}
		for _, u := range s.uses(tx, x) {
			if u.Outlet.ID == id {
				v.Use = u
			}
		}
		assets := map[int64]Asset{}
		for _, a := range s.assets.List(tx, nil) {
			assets[a.ID] = a
			v.Tags[a.ID] = a.Tag
			if a.Place == AtOutlet && a.PlaceID == id {
				v.Assets = append(v.Assets, x.row(a))
			}
		}
		for _, m := range x.running {
			if (m.To == AtOutlet && m.ToID == id) || (m.From == AtOutlet && m.FromID == id) {
				v.Moves = append(v.Moves, x.move(m, assets[m.AssetID]))
			}
		}
		for _, c := range s.checks.List(tx, func(c Check) bool { return c.OutletID == id }) {
			v.Checks = append(v.Checks, x.check(c, assets[c.AssetID]))
		}
		for _, st := range s.stays.List(tx, func(o Stay) bool { return o.Place == AtOutlet && o.PlaceID == id && !o.To.IsZero() }) {
			v.Before = append(v.Before, StayRow{st, ""})
		}
		v.Sales = s.sales.List(tx, func(o Sale) bool { return o.OutletID == id })
		v.History = s.log.For(tx, "shop", id)
		return nil
	})
	sort.Slice(v.Assets, func(i, j int) bool { return v.Assets[i].Tag < v.Assets[j].Tag })
	sort.Slice(v.Sales, func(i, j int) bool { return v.Sales[i].Month < v.Sales[j].Month })
	if len(v.Sales) > 12 {
		v.Sales = v.Sales[len(v.Sales)-12:]
	}
	newest(v.Moves, func(r MoveRow) int64 { return r.ID })
	newest(v.Before, func(r StayRow) int64 { return r.ID })
	if newest(v.Checks, func(r CheckRow) int64 { return r.ID }); len(v.Checks) > 20 {
		v.Checks = v.Checks[:20]
	}
	return v, err
}

func (s *Service) assetMap(tx *store.Tx) map[int64]Asset {
	out := map[int64]Asset{}
	for _, a := range s.assets.List(tx, nil) {
		out[a.ID] = a
	}
	return out
}

// Moves lists moves. The unfinished ones come first by day, then the newest.
func (s *Service) Moves(q, status string) (out []MoveRow, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		x, assets := s.index(tx), s.assetMap(tx)
		for _, m := range x.moves {
			r := x.move(m, assets[m.AssetID])
			if (status == "" || m.Status == status || (status == "running" && m.Running())) && contains(q, m.Number(), r.Asset.Tag, r.FromName, r.ToName, m.Carrier, m.Agreement) {
				out = append(out, r)
			}
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Running() != b.Running() {
			return a.Running()
		}
		if a.Running() && a.On != b.On {
			return a.On < b.On
		}
		return a.ID > b.ID
	})
	return out, err
}

// MoveDetail loads one move with the settings for the handover note.
func (s *Service) MoveDetail(id int64) (out MoveRow, shop Outlet, cfg Settings, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		m, err := s.moves.Get(tx, id)
		if err != nil {
			return err
		}
		x := s.index(tx)
		cfg = x.cfg
		if m.To == AtOutlet {
			shop = x.outlets[m.ToID]
		} else if m.From == AtOutlet {
			shop = x.outlets[m.FromID]
		}
		out = x.move(m, s.assetMap(tx)[m.AssetID])
		return nil
	})
	return out, shop, cfg, err
}

// Checks lists checks, the newest first.
func (s *Service) Checks(q string, pending bool) (out []CheckRow, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		x, assets := s.index(tx), s.assetMap(tx)
		for _, c := range s.checks.List(tx, func(c Check) bool { return !pending || c.Pending }) {
			if r := x.check(c, assets[c.AssetID]); contains(q, r.Asset.Tag, r.Shop, c.By) {
				out = append(out, r)
			}
		}
		return nil
	})
	return newest(out, func(r CheckRow) int64 { return r.ID }), err
}

// Repairs lists repairs: the unfinished first, urgent before old.
func (s *Service) Repairs(q, status string) (out []RepairRow, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		x, assets := s.index(tx), s.assetMap(tx)
		for _, v := range s.repairs.List(tx, nil) {
			r := x.repair(v, assets[v.AssetID])
			if (status == "" || v.Status == status || (status == "running" && v.Running())) && contains(q, v.Number(), r.Asset.Tag, r.Where, v.Technician, v.Problem) {
				out = append(out, r)
			}
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch {
		case a.Running() != b.Running():
			return a.Running()
		case a.Running() && a.Urgent != b.Urgent:
			return a.Urgent
		case a.Running():
			return a.ID < b.ID
		}
		return a.ID > b.ID
	})
	return out, err
}

// RepairDetail loads one repair.
func (s *Service) RepairDetail(id int64) (out RepairRow, cfg Settings, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		r, err := s.repairs.Get(tx, id)
		if err != nil {
			return err
		}
		x := s.index(tx)
		cfg = x.cfg
		out = x.repair(r, s.assetMap(tx)[r.AssetID])
		return nil
	})
	return out, cfg, err
}

// Fleet is the state and the cost of one type.
type Fleet struct {
	Type    Type
	Places  map[string]int
	Count   int     // without scrapped
	Value   float64 // book value
	Repairs int     // reported in the last 365 days, without services
	Cost    float64 // of repairs finished in the last 365 days
	Rate    float64 // repairs ÷ assets
	Busy    float64 // % of the last 90 days that the assets spent in shops
}

// CostEach is the repair cost for one asset in a year.
func (f Fleet) CostEach() float64 {
	if f.Count == 0 {
		return 0
	}
	return f.Cost / float64(f.Count)
}

// busyShare is the time in shops as a part of the whole recorded time, in %.
func busyShare(stays []Stay, from, to time.Time) float64 {
	all, shop := 0.0, 0.0
	for _, st := range stays {
		if st.Place == Scrapped {
			continue
		}
		d := st.Days(from, to)
		all += d
		if st.Place == AtOutlet {
			shop += d
		}
	}
	if all <= 0 {
		return 0
	}
	return shop / all * 100
}

// Fleets sums up all types.
func (s *Service) Fleets() (out []Fleet, cfg Settings, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		cfg = s.config(tx)
		now := time.Now()
		year := now.AddDate(0, 0, -365)
		by, typeOf, stays := map[int64]*Fleet{}, map[int64]int64{}, map[int64][]Stay{}
		for _, t := range s.types.List(tx, nil) {
			by[t.ID] = &Fleet{Type: t, Places: map[string]int{}}
		}
		for _, a := range s.assets.List(tx, nil) {
			f := by[a.TypeID]
			typeOf[a.ID] = a.TypeID
			f.Places[a.Place]++
			if a.Place != Scrapped {
				f.Count++
				f.Value += a.BookValue(f.Type.Life, Today())
			}
		}
		for _, r := range s.repairs.List(tx, func(r Repair) bool { return r.Status != Cancelled }) {
			f := by[typeOf[r.AssetID]]
			if r.CreatedAt.After(year) && r.Problem != "Preventive service" {
				f.Repairs++
			}
			if r.EndedAt.After(year) {
				f.Cost += r.Cost
			}
		}
		for _, st := range s.stays.List(tx, nil) {
			stays[typeOf[st.AssetID]] = append(stays[typeOf[st.AssetID]], st)
		}
		for id, f := range by {
			if f.Count > 0 {
				f.Rate = float64(f.Repairs) / float64(f.Count)
			}
			f.Busy = busyShare(stays[id], now.AddDate(0, 0, -90), now)
			out = append(out, *f)
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Type.Code < out[j].Type.Code })
	return out, cfg, err
}

// Home is the overview.
type Home struct {
	Settings Settings
	Empty    bool
	Places   map[string]int
	Total    int
	Value    float64
	Findings []CheckRow
	Moves    []MoveRow // late or due within a week
	Repairs  []RepairRow
	Closing  []AssetRow // in shops that close within 30 days
	Checks   int        // overdue
	Services int        // overdue
	Weak     int
}

// Home collects what needs attention.
func (s *Service) Home() (h Home, err error) {
	if h.Findings, err = s.Checks("", true); err != nil {
		return h, err
	}
	moves, err := s.Moves("", "running")
	if err != nil {
		return h, err
	}
	week := DayOf(time.Now().AddDate(0, 0, 7))
	for _, m := range moves {
		if m.On <= week {
			h.Moves = append(h.Moves, m)
		}
	}
	if h.Repairs, err = s.Repairs("", "running"); err != nil {
		return h, err
	}
	err = s.db.View(func(tx *store.Tx) error {
		x := s.index(tx)
		h.Settings, h.Places = x.cfg, map[string]int{}
		h.Empty = len(x.types) == 0
		soon := DayOf(time.Now().AddDate(0, 0, 30))
		for _, a := range s.assets.List(tx, nil) {
			r := x.row(a)
			h.Places[a.Place]++
			if a.Place != Scrapped {
				h.Total++
				h.Value += r.Value
			}
			if r.CheckLate() {
				h.Checks++
			}
			if r.ServiceLate() {
				h.Services++
			}
			if r.Closes != "" && r.Closes <= soon && r.Move.ID == 0 {
				h.Closing = append(h.Closing, r)
			}
		}
		for _, u := range s.uses(tx, x) {
			if u.Assets > 0 && u.Weak() {
				h.Weak++
			}
		}
		return nil
	})
	sort.Slice(h.Closing, func(i, j int) bool { return h.Closing[i].Closes < h.Closing[j].Closes })
	return h, err
}

// Outlet returns one shop.
func (s *Service) Outlet(id int64) (o Outlet, err error) {
	err = s.db.View(func(tx *store.Tx) error { o, err = s.outlets.Get(tx, id); return err })
	return o, err
}

// OutletByCode finds a shop for the API.
func (s *Service) OutletByCode(code string) (o Outlet, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		var ok bool
		if o, ok = s.outlets.First(tx, func(o Outlet) bool { return same(o.Code, code) }); !ok {
			return fault.Invalid("shop", "There is no shop “%s”.", code)
		}
		return nil
	})
	return o, err
}
