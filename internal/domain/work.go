package domain

import (
	"fmt"
	"strings"
	"time"

	"zenvosoft.com/cooler-and-display-asset-tracker/internal/platform/fault"
	"zenvosoft.com/cooler-and-display-asset-tracker/internal/platform/store"
)

// placeName is the readable place of an asset or a move.
func (s *Service) placeName(tx *store.Tx, place string, id int64) string {
	switch place {
	case AtDepot:
		if d, err := s.depots.Get(tx, id); err == nil {
			return d.Code + " " + d.Name
		}
	case AtOutlet:
		if o, err := s.outlets.Get(tx, id); err == nil {
			return o.Label()
		}
	case InTransit:
		if m, err := s.moves.Get(tx, id); err == nil {
			return "on the way to " + s.placeName(tx, m.To, m.ToID)
		}
	}
	return PlaceLabel(place)
}

// target checks that an asset can go to a place, and returns its name.
func (s *Service) target(tx *store.Tx, place string, id int64) (string, error) {
	switch place {
	case AtDepot:
		if d, err := s.depots.Get(tx, id); err == nil && d.Active {
			return d.Code + " " + d.Name, nil
		}
	case AtOutlet:
		if o, err := s.outlets.Get(tx, id); err == nil && o.Active {
			if o.Closes != "" && o.Closes <= Today() {
				return "", fault.Invalid("to", "%s closes on %s. Do not bring anything there.", o.Label(), o.Closes.Text())
			}
			return o.Label(), nil
		}
	}
	return "", fault.Invalid("to", "Choose an active depot or shop.")
}

// setPlace ends the present stay of an asset and starts the next one.
func (s *Service) setPlace(tx *store.Tx, a *Asset, place string, id int64, how string) error {
	now := time.Now().UTC()
	if old, ok := s.stays.First(tx, func(x Stay) bool { return x.AssetID == a.ID && x.To.IsZero() }); ok {
		old.To = now
		if err := s.stays.Update(tx, &old); err != nil {
			return err
		}
	}
	if err := s.stays.Insert(tx, &Stay{AssetID: a.ID, Place: place, PlaceID: id, From: now, How: how}); err != nil {
		return err
	}
	a.Place, a.PlaceID, a.Since = place, id, now
	return s.assets.Update(tx, a)
}

func (s *Service) runningMove(tx *store.Tx, assetID int64) (Move, bool) {
	return s.moves.First(tx, func(m Move) bool { return m.AssetID == assetID && m.Running() })
}

// ParsePlace reads "depot:3" or "outlet:7" from a form.
func ParsePlace(v string) (place string, id int64) {
	kind, n, _ := strings.Cut(v, ":")
	if _, err := fmt.Sscan(n, &id); err != nil || (kind != AtDepot && kind != AtOutlet) {
		return "", 0
	}
	return kind, id
}

// PlanMove plans to bring an asset to a depot or a shop.
func (s *Service) PlanMove(actor string, m Move) (int64, error) {
	err := s.db.Update(func(tx *store.Tx) error {
		a, err := s.assets.Get(tx, m.AssetID)
		if err != nil {
			return err
		}
		if a.Place != AtDepot && a.Place != AtOutlet {
			return fault.Invalid("", "%s is “%s”, so it cannot be moved.", a.Tag, strings.ToLower(PlaceLabel(a.Place)))
		}
		if old, ok := s.runningMove(tx, a.ID); ok {
			return fault.Invalid("", "%s already has the unfinished move %s.", a.Tag, old.Number())
		}
		if m.To == a.Place && m.ToID == a.PlaceID {
			return fault.Invalid("to", "The asset is already there.")
		}
		name, err := s.target(tx, m.To, m.ToID)
		if err != nil {
			return err
		}
		if m.On < Today() {
			return fault.Invalid("on", "The day is in the past.")
		}
		if m.To == AtOutlet {
			if x, ok := s.repairs.First(tx, func(x Repair) bool { return x.AssetID == a.ID && x.Running() }); ok {
				return fault.Invalid("to", "%s has the open repair %s. Finish it before the asset goes to a shop.", a.Tag, x.Number())
			}
			if a.Condition == "Not usable" {
				return fault.Invalid("to", "The condition of %s is “Not usable”.", a.Tag)
			}
		}
		m.From, m.FromID, m.Status, m.By = a.Place, a.PlaceID, Planned, actor
		if err := s.moves.Insert(tx, &m); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "move planned", "asset", a.ID, fmt.Sprintf("%s on %s from %s to %s", m.Number(), m.On.Text(), s.placeName(tx, m.From, m.FromID), name))
	})
	return m.ID, err
}

func (s *Service) editMove(tx *store.Tx, id int64, want string) (m Move, a Asset, err error) {
	if m, err = s.moves.Get(tx, id); err != nil {
		return m, a, err
	}
	if m.Status != want {
		return m, a, fault.Invalid("", "%s is %s, so this step is not possible.", m.Number(), m.Status)
	}
	a, err = s.assets.Get(tx, m.AssetID)
	return m, a, err
}

// Load records that the asset has left its place. The tag is typed or scanned
// again, because the wrong cooler on the truck is the usual mistake.
func (s *Service) Load(actor string, id int64, tag, carrier string) error {
	return s.db.Update(func(tx *store.Tx) error {
		m, a, err := s.editMove(tx, id, Planned)
		if err != nil {
			return err
		}
		if CleanTag(tag) != a.Tag {
			return fault.Invalid("tag", "The tag %s does not belong to this move. It is for %s.", CleanTag(tag), a.Tag)
		}
		if a.Place != m.From || a.PlaceID != m.FromID {
			return fault.Invalid("", "%s is no longer at the place where this move starts. Cancel the move and plan a new one.", a.Tag)
		}
		if x, ok := s.repairs.First(tx, func(x Repair) bool { return x.AssetID == a.ID && x.Running() }); ok && m.To == AtOutlet {
			return fault.Invalid("", "%s has the open repair %s. Finish it before the asset goes to a shop.", a.Tag, x.Number())
		}
		m.Status, m.LoadedAt = Loaded, time.Now().UTC()
		if carrier != "" {
			m.Carrier = carrier
		}
		if err := s.moves.Update(tx, &m); err != nil {
			return err
		}
		if err := s.setPlace(tx, &a, InTransit, m.ID, m.Number()); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "loaded", "asset", a.ID, m.Number()+" at "+s.placeName(tx, m.From, m.FromID))
	})
}

// Arrive ends a move at its destination.
func (s *Service) Arrive(actor string, id int64, receiver, agreement, condition string, deposit float64) error {
	return s.db.Update(func(tx *store.Tx) error {
		m, a, err := s.editMove(tx, id, Loaded)
		if err != nil {
			return err
		}
		if m.To == AtOutlet && (receiver == "" || agreement == "") {
			return fault.Invalid("receiver", "A delivery to a shop needs the name of the receiver and the number of the signed loan agreement.")
		}
		name, err := s.target(tx, m.To, m.ToID)
		if err != nil {
			return err
		}
		m.Status, m.EndedAt, m.EndedBy = Done, time.Now().UTC(), actor
		m.Receiver, m.Agreement, m.Condition, m.Deposit = receiver, agreement, condition, deposit
		if err := s.moves.Update(tx, &m); err != nil {
			return err
		}
		a.Condition, a.SeenAt = condition, m.EndedAt
		if err := s.setPlace(tx, &a, m.To, m.ToID, m.Number()); err != nil {
			return err
		}
		detail := m.Number() + " at " + name + ", condition " + condition
		if agreement != "" {
			detail += ", agreement " + agreement
		}
		return s.log.Add(tx, actor, "arrived", "asset", a.ID, detail)
	})
}

// Fail brings the asset back to where the move started.
func (s *Service) Fail(actor string, id int64, reason string) error {
	return s.db.Update(func(tx *store.Tx) error {
		m, a, err := s.editMove(tx, id, Loaded)
		if err != nil {
			return err
		}
		m.Status, m.EndedAt, m.EndedBy, m.Outcome = Failed, time.Now().UTC(), actor, reason
		if err := s.moves.Update(tx, &m); err != nil {
			return err
		}
		if err := s.setPlace(tx, &a, m.From, m.FromID, m.Number()+" failed"); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "move failed", "asset", a.ID, m.Number()+": "+reason+". Back at "+s.placeName(tx, m.From, m.FromID))
	})
}

// CancelMove ends a move before the asset was loaded.
func (s *Service) CancelMove(actor string, id int64, reason string) error {
	return s.db.Update(func(tx *store.Tx) error {
		m, a, err := s.editMove(tx, id, Planned)
		if err != nil {
			return err
		}
		m.Status, m.EndedAt, m.EndedBy, m.Outcome = Cancelled, time.Now().UTC(), actor, reason
		if err := s.moves.Update(tx, &m); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "move cancelled", "asset", a.ID, m.Number()+": "+reason)
	})
}

// AddCheck stores what a visitor found. A fault opens a repair, and a wrong
// place waits for the decision of a manager.
func (s *Service) AddCheck(actor string, c Check) (out Check, repair int64, err error) {
	err = s.db.Update(func(tx *store.Tx) error {
		a, err := s.assets.Get(tx, c.AssetID)
		if err != nil {
			return err
		}
		if a.Place == Scrapped {
			return fault.Invalid("", "%s was scrapped. If it stands in a shop, a wrong label or a wrong booking is likely. Tell a manager.", a.Tag)
		}
		here, err := s.outlets.Get(tx, c.OutletID)
		if err != nil {
			return fault.Invalid("outlet_id", "Choose the shop where you are.")
		}
		t, err := s.types.Get(tx, a.TypeID)
		if err != nil {
			return err
		}
		cfg := s.config(tx)
		c.By = actor
		onRecord := a.Place == AtOutlet && a.PlaceID == here.ID
		detail := "in " + here.Label()
		if c.Result == NotFound {
			if !onRecord {
				return fault.Invalid("result", "%s is not on record in %s, so it cannot be missing there.", a.Tag, here.Label())
			}
			c = Check{AssetID: a.ID, OutletID: here.ID, Result: NotFound, Note: c.Note, By: actor, Pending: true}
			detail = "not found " + detail
		} else {
			c.Result = Seen
			if !onRecord {
				c.Result, c.Pending = Elsewhere, true
				detail += ", on record: " + s.placeName(tx, a.Place, a.PlaceID)
			}
			if !t.Cools {
				c.HasTemp, c.Temp = false, 0
			}
			c.Warm = c.HasTemp && c.Temp > t.MaxTemp
			c.Foreign = c.HasOwn && c.Own < cfg.OwnShare
			if c.HasTemp {
				detail += fmt.Sprintf(", %g °C", c.Temp)
			}
			if c.HasOwn {
				detail += fmt.Sprintf(", own goods %g%%", c.Own)
			}
		}
		if c.Pending {
			// Only the newest finding needs a decision.
			for _, old := range s.checks.List(tx, func(x Check) bool { return x.AssetID == a.ID && x.Pending }) {
				old.Pending, old.Decision, old.DecidedBy = false, "a newer check followed", actor
				if err := s.checks.Update(tx, &old); err != nil {
					return err
				}
			}
		}
		if err := s.checks.Insert(tx, &c); err != nil {
			return err
		}
		if c.Result != NotFound {
			a.Condition = c.Condition
			if c.Result == Seen {
				a.SeenAt = c.CreatedAt
			}
			if err := s.assets.Update(tx, &a); err != nil {
				return err
			}
			if !c.Working || c.Warm {
				x := Repair{AssetID: a.ID, Problem: "Other", Detail: c.Note, Urgent: t.Cools}
				if t.Cools {
					x.Problem = "Not cooling"
				}
				if x.Detail == "" {
					x.Detail = "found at a check " + detail
				}
				if _, has := s.repairs.First(tx, func(o Repair) bool { return o.AssetID == a.ID && o.Running() }); !has {
					if err := s.addRepair(tx, actor, &x); err != nil {
						return err
					}
					repair = x.ID
				}
			}
		}
		return s.log.Add(tx, actor, "checked", "asset", a.ID, detail)
	})
	return c, repair, err
}

// Decisions about a check that does not fit the records.
const (
	DecideBook    = "book"
	DecideMissing = "missing"
	DecideKeep    = "keep"
)

// Decide settles a check that does not fit the records.
func (s *Service) Decide(actor string, id int64, what, reason string) (assetID int64, err error) {
	err = s.db.Update(func(tx *store.Tx) error {
		c, err := s.checks.Get(tx, id)
		if err != nil {
			return err
		}
		if !c.Pending {
			return fault.Invalid("", "This finding is already settled.")
		}
		a, err := s.assets.Get(tx, c.AssetID)
		if err != nil {
			return err
		}
		assetID = a.ID
		if a.Since.After(c.CreatedAt) && what != DecideKeep {
			return fault.Invalid("", "%s got another place after this check. Keep the place on record, or check again.", a.Tag)
		}
		if a.Place == InTransit && what != DecideKeep {
			return fault.Invalid("", "%s is in transit. Finish the move first.", a.Tag)
		}
		if m, ok := s.runningMove(tx, a.ID); ok && what != DecideKeep {
			return fault.Invalid("", "%s has the planned move %s. Cancel it first.", a.Tag, m.Number())
		}
		detail := ""
		switch {
		case what == DecideBook && c.Result == Elsewhere:
			before := s.placeName(tx, a.Place, a.PlaceID)
			a.SeenAt = c.CreatedAt
			if err := s.setPlace(tx, &a, AtOutlet, c.OutletID, "found at a check"); err != nil {
				return err
			}
			detail = "booked from " + before + " to " + s.placeName(tx, AtOutlet, c.OutletID)
		case what == DecideMissing && c.Result == NotFound:
			before := s.placeName(tx, a.Place, a.PlaceID)
			if err := s.setPlace(tx, &a, Missing, 0, "not found at a check"); err != nil {
				return err
			}
			detail = "missing, last place " + before
		case what == DecideKeep:
			detail = "place on record kept"
		default:
			return fault.Invalid("", "This decision does not fit the finding.")
		}
		c.Pending, c.Decision, c.DecidedBy = false, detail+": "+reason, actor
		if err := s.checks.Update(tx, &c); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "finding settled", "asset", a.ID, c.Decision)
	})
	return assetID, err
}

// Found books a missing asset into a depot.
func (s *Service) Found(actor string, id, depotID int64, reason string) error {
	return s.db.Update(func(tx *store.Tx) error {
		a, err := s.assets.Get(tx, id)
		if err != nil {
			return err
		}
		if a.Place != Missing {
			return fault.Invalid("", "%s is not missing.", a.Tag)
		}
		name, err := s.target(tx, AtDepot, depotID)
		if err != nil {
			return err
		}
		a.SeenAt = time.Now().UTC()
		if err := s.setPlace(tx, &a, AtDepot, depotID, "found again"); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "found again", "asset", id, "in "+name+". "+reason)
	})
}

// Scrap takes an asset out of use for good.
func (s *Service) Scrap(actor string, id int64, reason string) error {
	return s.db.Update(func(tx *store.Tx) error {
		a, err := s.assets.Get(tx, id)
		if err != nil {
			return err
		}
		if a.Place != AtDepot && a.Place != Missing {
			return fault.Invalid("", "Only an asset in a depot, or a missing one, can be written off. This one is “%s”.", strings.ToLower(PlaceLabel(a.Place)))
		}
		if m, ok := s.runningMove(tx, id); ok {
			return fault.Invalid("", "Cancel the move %s first.", m.Number())
		}
		for _, x := range s.repairs.List(tx, func(x Repair) bool { return x.AssetID == id && x.Running() }) {
			x.Status, x.EndedAt, x.Work = Cancelled, time.Now().UTC(), "asset scrapped"
			if err := s.repairs.Update(tx, &x); err != nil {
				return err
			}
		}
		from := s.placeName(tx, a.Place, a.PlaceID)
		if err := s.setPlace(tx, &a, Scrapped, 0, reason); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "scrapped", "asset", id, reason+". Last place: "+from)
	})
}

func (s *Service) addRepair(tx *store.Tx, actor string, x *Repair) error {
	x.Status, x.By = Open, actor
	if err := s.repairs.Insert(tx, x); err != nil {
		return err
	}
	return s.log.Add(tx, actor, "repair opened", "asset", x.AssetID, x.Number()+" "+x.Problem+". "+x.Detail)
}

// OpenRepair reports a fault or orders a service.
func (s *Service) OpenRepair(actor string, x Repair) (int64, error) {
	err := s.db.Update(func(tx *store.Tx) error {
		a, err := s.assets.Get(tx, x.AssetID)
		if err != nil {
			return err
		}
		if a.Place == Scrapped || a.Place == Missing {
			return fault.Invalid("", "%s is “%s”.", a.Tag, strings.ToLower(PlaceLabel(a.Place)))
		}
		if o, dup := s.repairs.First(tx, func(o Repair) bool { return o.AssetID == a.ID && o.Running() && o.Problem == x.Problem }); dup {
			return fault.Invalid("problem", "This is already reported as %s.", o.Number())
		}
		return s.addRepair(tx, actor, &x)
	})
	return x.ID, err
}

func (s *Service) editRepair(actor string, id int64, action string, change func(tx *store.Tx, x *Repair) (string, error)) error {
	return s.db.Update(func(tx *store.Tx) error {
		x, err := s.repairs.Get(tx, id)
		if err != nil {
			return err
		}
		if !x.Running() {
			return fault.Invalid("", "%s is already finished.", x.Number())
		}
		detail, err := change(tx, &x)
		if err != nil {
			return err
		}
		if err := s.repairs.Update(tx, &x); err != nil {
			return err
		}
		return s.log.Add(tx, actor, action, "asset", x.AssetID, x.Number()+" "+detail)
	})
}

// StartRepair gives a repair to a technician or a service company.
func (s *Service) StartRepair(actor string, id int64, technician string) error {
	return s.editRepair(actor, id, "repair started", func(_ *store.Tx, x *Repair) (string, error) {
		x.Technician = technician
		if x.StartedAt.IsZero() {
			x.StartedAt = time.Now().UTC()
		}
		x.Status = Working
		return "with " + x.Problem, nil
	})
}

// FinishRepair ends a repair with its cost.
func (s *Service) FinishRepair(actor string, id int64, work, condition string, cost float64) error {
	return s.editRepair(actor, id, "repair finished", func(tx *store.Tx, x *Repair) (string, error) {
		if x.Status != Working {
			return "", fault.Invalid("", "Enter first who does the repair.")
		}
		a, err := s.assets.Get(tx, x.AssetID)
		if err != nil {
			return "", err
		}
		x.Status, x.EndedAt, x.Work, x.Cost = Done, time.Now().UTC(), work, cost
		a.Condition = condition
		if x.Problem == "Preventive service" {
			a.Serviced = Today()
		}
		return fmt.Sprintf("%s, cost %g", work, cost), s.assets.Update(tx, &a)
	})
}

// CancelRepair ends a repair without work.
func (s *Service) CancelRepair(actor string, id int64, reason string) error {
	return s.editRepair(actor, id, "repair cancelled", func(_ *store.Tx, x *Repair) (string, error) {
		x.Status, x.EndedAt, x.Work = Cancelled, time.Now().UTC(), reason
		return reason, nil
	})
}
