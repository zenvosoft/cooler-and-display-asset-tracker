package domain

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"zenvosoft.com/cooler-and-display-asset-tracker/internal/platform/audit"
	"zenvosoft.com/cooler-and-display-asset-tracker/internal/platform/fault"
	"zenvosoft.com/cooler-and-display-asset-tracker/internal/platform/store"
)

// Service holds the tables and the rules.
type Service struct {
	db       *store.DB
	log      *audit.Log
	settings *store.Table[Settings, *Settings]
	types    *store.Table[Type, *Type]
	depots   *store.Table[Depot, *Depot]
	outlets  *store.Table[Outlet, *Outlet]
	assets   *store.Table[Asset, *Asset]
	stays    *store.Table[Stay, *Stay]
	moves    *store.Table[Move, *Move]
	checks   *store.Table[Check, *Check]
	repairs  *store.Table[Repair, *Repair]
	sales    *store.Table[Sale, *Sale]
}

// New registers the tables. Call it before the application runs.
func New(db *store.DB, log *audit.Log) *Service {
	return &Service{
		db: db, log: log,
		settings: store.NewTable[Settings](db, "settings"),
		types:    store.NewTable[Type](db, "types"),
		depots:   store.NewTable[Depot](db, "depots"),
		outlets:  store.NewTable[Outlet](db, "outlets"),
		assets:   store.NewTable[Asset](db, "assets"),
		stays:    store.NewTable[Stay](db, "stays"),
		moves:    store.NewTable[Move](db, "moves"),
		checks:   store.NewTable[Check](db, "checks"),
		repairs:  store.NewTable[Repair](db, "repairs"),
		sales:    store.NewTable[Sale](db, "sales"),
	}
}

func (s *Service) config(tx *store.Tx) Settings {
	if x, ok := s.settings.First(tx, nil); ok {
		return x
	}
	return Settings{Currency: "EUR", CheckDays: 90, OwnShare: 80, RepairDays: 7}
}

// put adds a record without an ID and replaces one with an ID.
func put[T any, P store.Row[T]](s *Service, tx *store.Tx, table *store.Table[T, P], v *T, actor, entity, detail string) error {
	m, action := P(v).GetMeta(), "created"
	if m.ID == 0 {
		if err := table.Insert(tx, v); err != nil {
			return err
		}
	} else {
		old, err := table.Get(tx, m.ID)
		if err != nil {
			return err
		}
		*m, action = *P(&old).GetMeta(), "changed"
		if err := table.Update(tx, v); err != nil {
			return err
		}
	}
	return s.log.Add(tx, actor, action, entity, P(v).GetMeta().ID, detail)
}

// Settings returns the company settings.
func (s *Service) Settings() (x Settings, err error) {
	err = s.db.View(func(tx *store.Tx) error { x = s.config(tx); return nil })
	return x, err
}

// SaveSettings changes the company settings.
func (s *Service) SaveSettings(actor string, x Settings) error {
	return s.db.Update(func(tx *store.Tx) error {
		x.Meta = s.config(tx).Meta
		return put(s, tx, s.settings, &x, actor, "settings", fmt.Sprintf("check within %d days, own share %g%%, repair within %d days", x.CheckDays, x.OwnShare, x.RepairDays))
	})
}

// Types lists the models by code.
func (s *Service) Types() (out []Type, err error) {
	err = s.db.View(func(tx *store.Tx) error { out = s.types.List(tx, nil); return nil })
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out, err
}

// SaveType adds or changes a model.
func (s *Service) SaveType(actor string, x Type) error {
	x.Code = strings.ToUpper(x.Code)
	return s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.types.First(tx, func(o Type) bool { return o.ID != x.ID && same(o.Code, x.Code) }); dup {
			return fault.Invalid("code", "The code %s is already used.", x.Code)
		}
		return put(s, tx, s.types, &x, actor, "type", fmt.Sprintf("%s, %d years, service every %d months, target %g cases, active %t", x.Label(), x.Life, x.Service, x.Target, x.Active))
	})
}

// Depots lists depots by code.
func (s *Service) Depots() (out []Depot, err error) {
	err = s.db.View(func(tx *store.Tx) error { out = s.depots.List(tx, nil); return nil })
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out, err
}

func (s *Service) freeCode(tx *store.Tx, code string, depotID, outletID int64) error {
	_, a := s.depots.First(tx, func(o Depot) bool { return o.ID != depotID && same(o.Code, code) })
	_, b := s.outlets.First(tx, func(o Outlet) bool { return o.ID != outletID && same(o.Code, code) })
	if a || b {
		return fault.Invalid("code", "The code %s is already used by a depot or a shop.", code)
	}
	return nil
}

func (s *Service) held(tx *store.Tx, place string, id int64) int {
	return s.assets.Count(tx, func(a Asset) bool { return a.Place == place && a.PlaceID == id })
}

// coming counts assets that are on their way to a place, or planned to go there.
func (s *Service) coming(tx *store.Tx, place string, id int64) int {
	return s.moves.Count(tx, func(m Move) bool {
		return m.Running() && ((m.To == place && m.ToID == id) || (m.Status == Loaded && m.From == place && m.FromID == id))
	})
}

// SaveDepot adds or changes a depot.
func (s *Service) SaveDepot(actor string, x Depot) error {
	x.Code = strings.ToUpper(x.Code)
	return s.db.Update(func(tx *store.Tx) error {
		if err := s.freeCode(tx, x.Code, x.ID, 0); err != nil {
			return err
		}
		if n := s.held(tx, AtDepot, x.ID) + s.coming(tx, AtDepot, x.ID); x.ID != 0 && !x.Active && n > 0 {
			return fault.Invalid("active", "%d assets are in this depot or on the way to it. Move them first.", n)
		}
		return put(s, tx, s.depots, &x, actor, "depot", fmt.Sprintf("%s %s, workshop %t, active %t", x.Code, x.Name, x.Workshop, x.Active))
	})
}

func (s *Service) putOutlet(tx *store.Tx, actor string, x *Outlet) error {
	if err := s.freeCode(tx, x.Code, 0, x.ID); err != nil {
		return err
	}
	if n := s.held(tx, AtOutlet, x.ID) + s.coming(tx, AtOutlet, x.ID); x.ID != 0 && !x.Active && n > 0 {
		return fault.Invalid("active", "%d assets are in this shop or on the way to it. Collect them before you close the record.", n)
	}
	// The history must not keep names and phone numbers: it is not erased.
	return put(s, tx, s.outlets, x, actor, "shop", fmt.Sprintf("%s, area %s, closes %s, active %t", x.Label(), x.Area, x.Closes.Text(), x.Active))
}

// SaveOutlet adds or changes a shop.
func (s *Service) SaveOutlet(actor string, x Outlet) (int64, error) {
	x.Code = strings.ToUpper(x.Code)
	err := s.db.Update(func(tx *store.Tx) error { return s.putOutlet(tx, actor, &x) })
	return x.ID, err
}

// ErasePersonal removes the contact of a shop and the names of all receivers
// there, also from the files on disk.
func (s *Service) ErasePersonal(actor string, id int64) error {
	err := s.db.Update(func(tx *store.Tx) error {
		x, err := s.outlets.Get(tx, id)
		if err != nil {
			return err
		}
		x.Contact, x.Phone = "", ""
		if err := s.outlets.Update(tx, &x); err != nil {
			return err
		}
		n := 0
		for _, m := range s.moves.List(tx, func(m Move) bool {
			return m.Receiver != "" && ((m.To == AtOutlet && m.ToID == id) || (m.From == AtOutlet && m.FromID == id))
		}) {
			m.Receiver = ""
			if err := s.moves.Update(tx, &m); err != nil {
				return err
			}
			n++
		}
		return s.log.Add(tx, actor, "personal data erased", "shop", id, fmt.Sprintf("contact, phone, and the receiver of %d moves", n))
	})
	if err != nil {
		return err
	}
	return s.db.Purge()
}

func (s *Service) putAsset(tx *store.Tx, actor string, a *Asset) error {
	if !validTag(a.Tag) {
		return fault.Invalid("tag", "A tag has 2 to 16 letters, digits or hyphens.")
	}
	if t, err := s.types.Get(tx, a.TypeID); err != nil || (!t.Active && a.ID == 0) {
		return fault.Invalid("type_id", "Choose an active type.")
	}
	if _, dup := s.assets.First(tx, func(o Asset) bool { return o.ID != a.ID && o.Tag == a.Tag }); dup {
		return fault.Invalid("tag", "The tag %s is already on another asset.", a.Tag)
	}
	if a.Serial != "" {
		if o, dup := s.assets.First(tx, func(o Asset) bool { return o.ID != a.ID && o.TypeID == a.TypeID && same(o.Serial, a.Serial) }); dup {
			return fault.Invalid("serial", "The serial number is already on asset %s.", o.Tag)
		}
	}
	if a.Bought > Today() {
		return fault.Invalid("bought", "The day of purchase is in the future.")
	}
	return nil
}

// AddAsset puts a new asset into a depot, or into a shop when you take over
// what already stands there.
func (s *Service) AddAsset(actor string, a Asset, place string, placeID int64) (int64, error) {
	a.Tag = CleanTag(a.Tag)
	err := s.db.Update(func(tx *store.Tx) error { return s.addAsset(tx, actor, &a, place, placeID) })
	return a.ID, err
}

func (s *Service) addAsset(tx *store.Tx, actor string, a *Asset, place string, placeID int64) error {
	if err := s.putAsset(tx, actor, a); err != nil {
		return err
	}
	name, err := s.target(tx, place, placeID)
	if err != nil {
		return err
	}
	a.Place, a.PlaceID, a.Since = place, placeID, time.Now().UTC()
	if err := s.assets.Insert(tx, a); err != nil {
		return err
	}
	if err := s.stays.Insert(tx, &Stay{AssetID: a.ID, Place: place, PlaceID: placeID, From: a.Since, How: "first record"}); err != nil {
		return err
	}
	return s.log.Add(tx, actor, "created", "asset", a.ID, a.Tag+" at "+name)
}

// UpdateAsset changes the master data. The place changes only through moves
// and checks.
func (s *Service) UpdateAsset(actor string, in Asset) error {
	in.Tag = CleanTag(in.Tag)
	return s.db.Update(func(tx *store.Tx) error {
		a, err := s.assets.Get(tx, in.ID)
		if err != nil {
			return err
		}
		detail := ""
		if a.Tag != in.Tag {
			detail = "tag before: " + a.Tag + ". "
		}
		a.Tag, a.TypeID, a.Serial, a.Bought, a.Price, a.Condition, a.Serviced, a.Note = in.Tag, in.TypeID, in.Serial, in.Bought, in.Price, in.Condition, in.Serviced, in.Note
		if err := s.putAsset(tx, actor, &a); err != nil {
			return err
		}
		if err := s.assets.Update(tx, &a); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "changed", "asset", a.ID, fmt.Sprintf("%s%s, serial %s, price %g, %s", detail, a.Tag, a.Serial, a.Price, a.Condition))
	})
}

// rows reads a CSV with a header line. Comma, semicolon and tab are accepted.
func rows(raw []byte, need, may []string) (out []map[string]string, err error) {
	text := strings.TrimSpace(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(string(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")))))
	first, _, _ := strings.Cut(text, "\n")
	r := csv.NewReader(strings.NewReader(text))
	r.TrimLeadingSpace, r.FieldsPerRecord = true, -1
	for _, sep := range ";\t" {
		if strings.Count(first, string(sep)) > strings.Count(first, string(r.Comma)) {
			r.Comma = sep
		}
	}
	head, err := r.Read()
	if err != nil {
		return nil, fault.Invalid("data", "The file is empty.")
	}
	all := append(append([]string{}, need...), may...)
	at := map[string]int{}
	for i, x := range head {
		x = strings.ToLower(strings.TrimSpace(x))
		if pick(all, x) == "" {
			return nil, fault.Invalid("data", "The column “%s” is not known. Possible: %s.", x, strings.Join(all, ", "))
		}
		at[x] = i
	}
	for _, x := range need {
		if _, ok := at[x]; !ok {
			return nil, fault.Invalid("data", "The column “%s” is missing in the first line.", x)
		}
	}
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fault.Invalid("data", "Line %d cannot be read: %v.", len(out)+2, err)
		}
		row := map[string]string{}
		for name, i := range at {
			if i < len(rec) {
				row[name] = strings.TrimSpace(rec[i])
			}
		}
		out = append(out, row)
	}
	if len(out) == 0 {
		return nil, fault.Invalid("data", "There is no line below the column names.")
	}
	return out, nil
}

func pick(list []string, v string) string {
	for _, x := range list {
		if same(x, v) {
			return x
		}
	}
	return ""
}

// each runs do for every row in one transaction: all rows or none.
func (s *Service) each(list []map[string]string, do func(tx *store.Tx, row map[string]string) error) error {
	return s.db.Update(func(tx *store.Tx) error {
		var bad []string
		for i, row := range list {
			if err := do(tx, row); err != nil {
				if _, ok := fault.As(err); !ok {
					return err
				}
				bad = append(bad, fmt.Sprintf("Line %d: %v", i+2, err))
			}
		}
		if len(bad) > 8 {
			bad = append(bad[:8], fmt.Sprintf("And %d more.", len(bad)-8))
		}
		if len(bad) > 0 {
			return fault.Invalid("data", "Nothing was imported. %s", strings.Join(bad, " "))
		}
		return nil
	})
}

func number(text, name string) (float64, error) {
	if text == "" {
		return 0, nil
	}
	n, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(n) || n < 0 || n > 1e9 {
		return 0, fault.Invalid("", "%s: “%s” is not a number from 0. Use a decimal point.", name, text)
	}
	return n, nil
}

func date(text, name string) (Day, error) {
	if text == "" {
		return "", nil
	}
	if t, err := time.Parse(time.DateOnly, text); err != nil || t.Year() < 1950 || t.Year() > 2100 {
		return "", fault.Invalid("", "%s: “%s” is not a date such as 2026-01-31.", name, text)
	}
	return Day(text), nil
}

// Columns of the imports.
var (
	OutletColumns = []string{"code", "name", "address", "area", "contact", "phone"}
	AssetColumns  = []string{"tag", "type", "place", "serial", "bought", "price", "condition", "note"}
	SaleColumns   = []string{"shop", "month", "cases"}
)

func short(v string, max int) string {
	if r := []rune(v); len(r) > max {
		return string(r[:max])
	}
	return v
}

// ImportOutlets adds and changes shops by code.
func (s *Service) ImportOutlets(actor string, raw []byte) (int, error) {
	list, err := rows(raw, OutletColumns[:1], OutletColumns[1:])
	if err != nil {
		return 0, err
	}
	return len(list), s.each(list, func(tx *store.Tx, row map[string]string) error {
		code := strings.ToUpper(row["code"])
		if code == "" || len(code) > 20 {
			return fault.Invalid("", "a code with up to 20 characters is needed.")
		}
		x, ok := s.outlets.First(tx, func(o Outlet) bool { return o.Code == code })
		if !ok {
			x = Outlet{Code: code, Active: true}
		}
		for name, to := range map[string]*string{"name": &x.Name, "address": &x.Address, "area": &x.Area, "contact": &x.Contact, "phone": &x.Phone} {
			if row[name] != "" {
				*to = short(row[name], 200)
			}
		}
		if x.Name == "" {
			return fault.Invalid("", "%s is new and needs a name.", code)
		}
		return s.putOutlet(tx, actor, &x)
	})
}

// ImportAssets adds new assets. place is the code of a depot or a shop.
func (s *Service) ImportAssets(actor string, raw []byte) (int, error) {
	list, err := rows(raw, AssetColumns[:3], AssetColumns[3:])
	if err != nil {
		return 0, err
	}
	return len(list), s.each(list, func(tx *store.Tx, row map[string]string) error {
		a := Asset{Tag: CleanTag(row["tag"]), Serial: short(row["serial"], 60), Note: short(row["note"], 500), Condition: Conditions[0]}
		t, ok := s.types.First(tx, func(t Type) bool { return same(t.Code, row["type"]) })
		if !ok {
			return fault.Invalid("", "there is no type “%s”.", row["type"])
		}
		a.TypeID = t.ID
		if row["condition"] != "" {
			if a.Condition = pick(Conditions, row["condition"]); a.Condition == "" {
				return fault.Invalid("", "the condition must be one of %s.", strings.Join(Conditions, ", "))
			}
		}
		if a.Bought, err = date(row["bought"], "bought"); err != nil {
			return err
		}
		if a.Price, err = number(row["price"], "price"); err != nil {
			return err
		}
		place, id := "", int64(0)
		if d, ok := s.depots.First(tx, func(d Depot) bool { return same(d.Code, row["place"]) }); ok {
			place, id = AtDepot, d.ID
		} else if o, ok := s.outlets.First(tx, func(o Outlet) bool { return same(o.Code, row["place"]) }); ok {
			place, id = AtOutlet, o.ID
		} else {
			return fault.Invalid("", "there is no depot or shop with the code “%s”.", row["place"])
		}
		return s.addAsset(tx, actor, &a, place, id)
	})
}

// ImportSales stores the cases sold by month. A month that is known gets the
// new number.
func (s *Service) ImportSales(actor string, raw []byte) (int, error) {
	list, err := rows(raw, SaleColumns, nil)
	if err != nil {
		return 0, err
	}
	now := time.Now().Format("2006-01")
	return len(list), s.each(list, func(tx *store.Tx, row map[string]string) error {
		o, ok := s.outlets.First(tx, func(o Outlet) bool { return same(o.Code, row["shop"]) })
		if !ok {
			return fault.Invalid("", "there is no shop “%s”.", row["shop"])
		}
		// Other systems often export the month as its first day.
		if _, err := time.Parse(time.DateOnly, row["month"]); err == nil {
			row["month"] = row["month"][:7]
		}
		if _, err := time.Parse("2006-01", row["month"]); err != nil || row["month"] > now {
			return fault.Invalid("", "“%s” is not a month up to now, such as 2026-03.", row["month"])
		}
		cases, err := number(row["cases"], "cases")
		if err != nil {
			return err
		}
		x, _ := s.sales.First(tx, func(x Sale) bool { return x.OutletID == o.ID && x.Month == row["month"] })
		x.OutletID, x.Month, x.Cases = o.ID, row["month"], cases
		return put(s, tx, s.sales, &x, actor, "sales", fmt.Sprintf("%s %s: %g cases", o.Code, x.Month, cases))
	})
}
