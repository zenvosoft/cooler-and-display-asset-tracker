package handlers

import (
	"fmt"
	"io"
	"net/http"

	"zenvosoft.com/cooler-and-display-asset-tracker/internal/domain"
	"zenvosoft.com/cooler-and-display-asset-tracker/internal/platform/store"
	"zenvosoft.com/cooler-and-display-asset-tracker/internal/platform/web"
)

func (h *handler) shopList(c *web.Ctx) error {
	list, areas, err := h.svc.Outlets(c.Query("q"), c.Query("area"), c.Query("all") == "on", c.Query("holding") == "on")
	if err != nil {
		return err
	}
	rows, pager := web.Paginate(c, list, 50)
	return c.Render("shops", "Shops", struct {
		F     *web.Form
		Areas []web.Option
		Rows  []domain.Use
		Pager web.Pager
	}{web.NewForm(map[string]string{"q": c.Query("q"), "area": c.Query("area"), "all": c.Query("all"), "holding": c.Query("holding")}), options(areas), rows, pager})
}

// shopCSV leaves out the contact, because the file leaves the application.
func (h *handler) shopCSV(c *web.Ctx) error {
	list, _, err := h.svc.Outlets("", "", true, false)
	if err != nil {
		return err
	}
	var rows [][]string
	for _, u := range list {
		o, state := u.Outlet, "active"
		if !o.Active {
			state = "not active"
		}
		rows = append(rows, []string{o.Code, o.Name, o.Address, o.Area, state, string(o.Closes), fmt.Sprint(u.Assets), dec(u.Value)})
	}
	return c.CSV("shops.csv", []string{"code", "name", "address", "area", "state", "closes", "assets", "book value"}, rows)
}

func (h *handler) shopNew(c *web.Ctx) error {
	return c.Render("shop_form", "New shop", recordForm{F: web.NewForm(map[string]string{"active": "on"})})
}

func (h *handler) shopEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	o, err := h.svc.Outlet(id)
	if err != nil {
		return err
	}
	return c.Render("shop_form", "Edit shop", recordForm{F: web.NewForm(map[string]string{"code": o.Code, "name": o.Name, "address": o.Address, "area": o.Area, "contact": o.Contact, "phone": o.Phone, "closes": string(o.Closes), "active": web.Checked(o.Active)}), ID: id})
}

func (h *handler) shopSave(c *web.Ctx) error {
	id, err := optionalID(c)
	if err != nil {
		return err
	}
	f := c.Form()
	o := domain.Outlet{
		Meta:    store.Meta{ID: id},
		Code:    f.Text("code", "Code", 20, true),
		Name:    f.Text("name", "Name", 120, true),
		Address: f.Text("address", "Address", 200, false),
		Area:    f.Text("area", "Area", 60, false),
		Contact: f.Text("contact", "Contact", 100, false),
		Phone:   f.Text("phone", "Phone", 40, false),
		Closes:  domain.DayOf(f.Date("closes", "Closes", false)),
		Active:  f.Bool("active"),
	}
	if f.OK() {
		saved, err := h.svc.SaveOutlet(c.Actor(), o)
		if err == nil {
			return c.Redirect(fmt.Sprintf("/shops/%d", saved), "ok", "Shop saved.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("shop_form", "Shop", recordForm{F: f, ID: id})
}

func (h *handler) shopShow(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := h.svc.OutletDetail(id)
	if err != nil {
		return err
	}
	var chart []web.Point
	for _, x := range v.Sales {
		chart = append(chart, web.Point{Label: x.Month, Value: x.Cases, Text: dec(x.Cases)})
	}
	return c.Render("shop", v.Outlet.Label(), struct {
		domain.OutletView
		Chart []web.Point
	}{v, chart})
}

func (h *handler) shopErase(c *web.Ctx) error {
	return act(c, "Contact, phone and names of receivers erased.", func(id int64, _ *web.Form) (string, error) {
		return fmt.Sprintf("/shops/%d", id), h.svc.ErasePersonal(c.Actor(), id)
	})
}

var moveStates = []web.Option{{Value: "running", Label: "Not finished"}, {Value: domain.Planned, Label: "Planned"}, {Value: domain.Loaded, Label: "Loaded"}, {Value: domain.Done, Label: "Done"}, {Value: domain.Failed, Label: "Failed"}, {Value: domain.Cancelled, Label: "Cancelled"}}
var repairStates = []web.Option{{Value: "running", Label: "Not finished"}, {Value: domain.Open, Label: "Open"}, {Value: domain.Working, Label: "In work"}, {Value: domain.Done, Label: "Done"}, {Value: domain.Cancelled, Label: "Cancelled"}}

type listPage[T any] struct {
	F      *web.Form
	States []web.Option
	Rows   []T
	Pager  web.Pager
}

func newList[T any](c *web.Ctx, list []T, states []web.Option) listPage[T] {
	rows, pager := web.Paginate(c, list, 50)
	return listPage[T]{web.NewForm(map[string]string{"q": c.Query("q"), "status": c.Query("status")}), states, rows, pager}
}

func (h *handler) moveList(c *web.Ctx) error {
	list, err := h.svc.Moves(c.Query("q"), c.Query("status"))
	if err != nil {
		return err
	}
	return c.Render("moves", "Moves", newList(c, list, moveStates))
}

func (h *handler) moveCSV(c *web.Ctx) error {
	list, err := h.svc.Moves("", "")
	if err != nil {
		return err
	}
	var rows [][]string
	for _, m := range list {
		rows = append(rows, []string{m.Number(), m.Asset.Tag, m.Type.Code, m.FromName, m.ToName, string(m.On), m.Status, m.Carrier, string(domain.DayOf(m.LoadedAt)), string(domain.DayOf(m.EndedAt)), m.Agreement, dec(m.Deposit), m.Move.Condition, m.Reason, m.Outcome})
	}
	return c.CSV("moves.csv", []string{"move", "tag", "type", "from", "to", "day", "state", "carrier", "loaded", "ended", "agreement", "deposit", "condition", "reason", "outcome"}, rows)
}

func (h *handler) moveShow(c *web.Ctx) error { return h.movePageOf(c, "move") }
func (h *handler) moveNote(c *web.Ctx) error { return h.movePageOf(c, "note") }

func (h *handler) movePageOf(c *web.Ctx, page string) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	m, shop, cfg, err := h.svc.MoveDetail(id)
	if err != nil {
		return err
	}
	return c.Render(page, m.Number(), struct {
		domain.MoveRow
		Shop       domain.Outlet
		Settings   domain.Settings
		F          *web.Form
		Conditions []web.Option
	}{m, shop, cfg, web.NewForm(map[string]string{"condition": m.Asset.Condition, "carrier": m.Carrier}), options(domain.Conditions)})
}

func (h *handler) moveLoad(c *web.Ctx) error {
	return act(c, "Loaded. The asset is in transit now.", func(id int64, f *web.Form) (string, error) {
		tag, carrier := f.Text("tag", "Tag", 20, true), f.Text("carrier", "Carrier", 100, false)
		if !f.OK() {
			return "", formFault(f)
		}
		return fmt.Sprintf("/moves/%d", id), h.svc.Load(c.Actor(), id, tag, carrier)
	})
}

func (h *handler) moveArrive(c *web.Ctx) error {
	return act(c, "Arrived. The new place is on record.", func(id int64, f *web.Form) (string, error) {
		receiver, agreement := f.Text("receiver", "Receiver", 100, false), f.Text("agreement", "Agreement", 40, false)
		condition, deposit := f.Choice("condition", "Condition", options(domain.Conditions), true), f.Float("deposit", "Deposit", 0, 1e9, false)
		if !f.OK() {
			return "", formFault(f)
		}
		return fmt.Sprintf("/moves/%d", id), h.svc.Arrive(c.Actor(), id, receiver, agreement, condition, deposit)
	})
}

func (h *handler) moveFail(c *web.Ctx) error {
	return reasoned(c, "The asset is back where the move started.", "/moves/%d", func(id int64, reason string) error { return h.svc.Fail(c.Actor(), id, reason) })
}

func (h *handler) moveCancel(c *web.Ctx) error {
	return reasoned(c, "Move cancelled.", "/moves/%d", func(id int64, reason string) error { return h.svc.CancelMove(c.Actor(), id, reason) })
}

func (h *handler) checkList(c *web.Ctx) error {
	list, err := h.svc.Checks(c.Query("q"), c.Query("status") == "pending")
	if err != nil {
		return err
	}
	return c.Render("checks", "Checks", newList(c, list, []web.Option{{Value: "pending", Label: "Waiting for a decision"}}))
}

func (h *handler) checkDecide(c *web.Ctx) error {
	return act(c, "Finding settled.", func(id int64, f *web.Form) (string, error) {
		what, reason := f.Text("decision", "Decision", 20, true), f.Text("reason", "Reason", 300, true)
		if !f.OK() {
			return "", formFault(f)
		}
		asset, err := h.svc.Decide(c.Actor(), id, what, reason)
		return fmt.Sprintf("/equipment/%d", asset), err
	})
}

func (h *handler) repairList(c *web.Ctx) error {
	list, err := h.svc.Repairs(c.Query("q"), c.Query("status"))
	if err != nil {
		return err
	}
	return c.Render("repairs", "Repairs", newList(c, list, repairStates))
}

func (h *handler) repairCSV(c *web.Ctx) error {
	list, err := h.svc.Repairs("", "")
	if err != nil {
		return err
	}
	var rows [][]string
	for _, r := range list {
		rows = append(rows, []string{r.Number(), r.Asset.Tag, r.Type.Code, r.Problem, r.Detail, r.Status, string(domain.DayOf(r.CreatedAt)), string(domain.DayOf(r.StartedAt)), string(domain.DayOf(r.EndedAt)), dec(r.Age().Hours() / 24), r.Technician, r.Work, dec(r.Cost)})
	}
	return c.CSV("repairs.csv", []string{"repair", "tag", "type", "problem", "detail", "state", "reported", "started", "ended", "days", "technician", "work", "cost"}, rows)
}

func (h *handler) repairShow(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	r, cfg, err := h.svc.RepairDetail(id)
	if err != nil {
		return err
	}
	return c.Render("repair", r.Number(), struct {
		domain.RepairRow
		Settings   domain.Settings
		F          *web.Form
		Conditions []web.Option
		Days       float64
	}{r, cfg, web.NewForm(map[string]string{"technician": r.Technician, "condition": "Good"}), options(domain.Conditions), r.Age().Hours() / 24})
}

func (h *handler) repairStart(c *web.Ctx) error {
	return act(c, "Repair started.", func(id int64, f *web.Form) (string, error) {
		who := f.Text("technician", "Technician or company", 100, true)
		if !f.OK() {
			return "", formFault(f)
		}
		return fmt.Sprintf("/repairs/%d", id), h.svc.StartRepair(c.Actor(), id, who)
	})
}

func (h *handler) repairFinish(c *web.Ctx) error {
	return act(c, "Repair finished.", func(id int64, f *web.Form) (string, error) {
		work, condition, cost := f.Text("work", "Work done", 1000, true), f.Choice("condition", "Condition", options(domain.Conditions), true), f.Float("cost", "Cost", 0, 1e9, false)
		if !f.OK() {
			return "", formFault(f)
		}
		return fmt.Sprintf("/repairs/%d", id), h.svc.FinishRepair(c.Actor(), id, work, condition, cost)
	})
}

func (h *handler) repairCancel(c *web.Ctx) error {
	return reasoned(c, "Repair cancelled.", "/repairs/%d", func(id int64, reason string) error { return h.svc.CancelRepair(c.Actor(), id, reason) })
}

type apiRow struct {
	Tag       string  `json:"tag"`
	Type      string  `json:"type"`
	Serial    string  `json:"serial,omitempty"`
	State     string  `json:"state"`
	Place     string  `json:"place"`
	Since     string  `json:"since"`
	LastSeen  string  `json:"last_seen,omitempty"`
	NextCheck string  `json:"next_check,omitempty"`
	Condition string  `json:"condition"`
	Repair    string  `json:"repair,omitempty"`
	Value     float64 `json:"book_value"`
}

func toAPI(r domain.AssetRow) apiRow {
	out := apiRow{Tag: r.Tag, Type: r.Type.Code, Serial: r.Serial, State: r.Place, Place: r.Where, Since: string(domain.DayOf(r.Since)), LastSeen: string(domain.DayOf(r.SeenAt)), NextCheck: string(r.Due), Condition: r.Condition, Value: r.Value}
	if r.Repair.ID != 0 {
		out.Repair = r.Repair.Number() + " " + r.Repair.Problem
	}
	return out
}

func (h *handler) apiAssets(c *web.Ctx) error {
	shop := int64(0)
	if code := c.Query("shop"); code != "" {
		o, err := h.svc.OutletByCode(code)
		if err != nil {
			return err
		}
		shop = o.ID
	}
	list, _, err := h.svc.Assets(domain.Filter{Place: c.Query("state"), Q: c.Query("q")})
	if err != nil {
		return err
	}
	out := []apiRow{}
	for _, r := range list {
		if shop == 0 || (r.Place == domain.AtOutlet && r.PlaceID == shop) {
			out = append(out, toAPI(r))
		}
	}
	return c.JSON(http.StatusOK, out)
}

func (h *handler) apiAsset(c *web.Ctx) error {
	r, err := h.svc.ByTag(c.Query("tag"))
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, toAPI(r))
}

// apiCheck takes a check from a scanner or a visit application.
func (h *handler) apiCheck(c *web.Ctx) error {
	in := struct {
		Tag       string   `json:"tag"`
		Shop      string   `json:"shop"`
		Result    string   `json:"result"`
		Working   *bool    `json:"working"`
		Condition string   `json:"condition"`
		Temp      *float64 `json:"temperature"`
		Own       *float64 `json:"own_goods"`
		Note      string   `json:"note"`
	}{Result: domain.Seen}
	if err := c.ReadJSON(&in); err != nil {
		return err
	}
	a, err := h.svc.ByTag(in.Tag)
	if err != nil {
		return err
	}
	o, err := h.svc.OutletByCode(in.Shop)
	if err != nil {
		return err
	}
	v := map[string]string{"outlet_id": web.IDString(o.ID), "result": in.Result, "condition": in.Condition, "note": in.Note, "working": web.Checked(in.Working == nil || *in.Working)}
	if in.Condition == "" {
		v["condition"] = a.Condition
	}
	if in.Temp != nil {
		v["temp"] = web.FormatFloat(*in.Temp)
	}
	if in.Own != nil {
		v["own"] = web.FormatFloat(*in.Own)
	}
	f := web.NewForm(v)
	x := readCheck(f)
	if !f.OK() {
		return formFault(f)
	}
	x.AssetID = a.ID
	x, repair, err := h.svc.AddCheck(c.Actor(), x)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, map[string]any{"result": x.Result, "needs_decision": x.Pending, "too_warm": x.Warm, "foreign_goods": x.Foreign, "repair_opened": repair != 0})
}

func (h *handler) apiSales(c *web.Ctx) error {
	raw, err := io.ReadAll(c.R.Body)
	if err != nil {
		return err
	}
	n, err := h.svc.ImportSales(c.Actor(), raw)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, map[string]int{"lines": n})
}
