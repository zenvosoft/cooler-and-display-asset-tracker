package handlers

import (
	"fmt"

	"zenvosoft.com/cooler-and-display-asset-tracker/internal/domain"
	"zenvosoft.com/cooler-and-display-asset-tracker/internal/platform/store"
	"zenvosoft.com/cooler-and-display-asset-tracker/internal/platform/web"
)

func (h *handler) typeOptions(all bool) (out []web.Option, err error) {
	list, err := h.svc.Types()
	for _, x := range list {
		if x.Active || all {
			out = append(out, web.Option{Value: web.IDString(x.ID), Label: x.Label()})
		}
	}
	return out, err
}

// placeOptions lists active depots and shops as "depot:1" and "outlet:7".
func (h *handler) placeOptions() (out []web.Option, err error) {
	depots, err := h.svc.Depots()
	if err != nil {
		return nil, err
	}
	for _, x := range depots {
		if x.Active {
			out = append(out, web.Option{Value: fmt.Sprintf("%s:%d", domain.AtDepot, x.ID), Label: "Depot " + x.Code + " " + x.Name})
		}
	}
	shops, _, err := h.svc.Outlets("", "", false, false)
	for _, x := range shops {
		out = append(out, web.Option{Value: fmt.Sprintf("%s:%d", domain.AtOutlet, x.Outlet.ID), Label: x.Outlet.Label() + ", " + x.Outlet.Address})
	}
	return out, err
}

func (h *handler) shopOptions() (out []web.Option, err error) {
	shops, _, err := h.svc.Outlets("", "", false, false)
	for _, x := range shops {
		out = append(out, web.Option{Value: web.IDString(x.Outlet.ID), Label: x.Outlet.Label() + ", " + x.Outlet.Address})
	}
	return out, err
}

func (h *handler) depotOptions() (out []web.Option, err error) {
	list, err := h.svc.Depots()
	for _, x := range list {
		if x.Active {
			out = append(out, web.Option{Value: web.IDString(x.ID), Label: x.Code + " " + x.Name})
		}
	}
	return out, err
}

var onlyOptions = []web.Option{{Value: domain.OnlyCheck, Label: "Check overdue"}, {Value: domain.OnlyService, Label: "Service overdue"}, {Value: domain.OnlyRepair, Label: "Open repair"}, {Value: domain.OnlyClosing, Label: "Shop closes"}}

type assetPage struct {
	F                     *web.Form
	Rows                  []domain.AssetRow
	Pager                 web.Pager
	Count                 int
	Types, Depots, Places []web.Option
	Areas, Only           []web.Option
	Settings              domain.Settings
	Query                 string
}

func (h *handler) loadAssets(c *web.Ctx) (d assetPage, list []domain.AssetRow, err error) {
	v := map[string]string{}
	for _, k := range []string{"q", "place", "area", "only", "type", "depot"} {
		v[k] = c.Query(k)
	}
	d.F = web.NewForm(v)
	filter := domain.Filter{Q: v["q"], Place: v["place"], Area: v["area"], Only: v["only"], TypeID: d.F.ID("type", "Type", false), DepotID: d.F.ID("depot", "Depot", false)}
	if !d.F.OK() {
		return d, nil, formFault(d.F)
	}
	list, areas, err := h.svc.Assets(filter)
	if err != nil {
		return d, nil, err
	}
	if d.Count = len(list); c.R.URL.RawQuery != "" {
		d.Query = "?" + c.R.URL.RawQuery
	}
	d.Places, d.Areas, d.Only = places(), options(areas), onlyOptions
	if d.Types, err = h.typeOptions(true); err != nil {
		return d, nil, err
	}
	if d.Depots, err = h.depotOptions(); err != nil {
		return d, nil, err
	}
	d.Settings, err = h.svc.Settings()
	return d, list, err
}

func (h *handler) assetList(c *web.Ctx) error {
	d, list, err := h.loadAssets(c)
	if err != nil {
		return err
	}
	d.Rows, d.Pager = web.Paginate(c, list, 50)
	return c.Render("assets", "Assets", d)
}

func (h *handler) assetCSV(c *web.Ctx) error {
	_, list, err := h.loadAssets(c)
	if err != nil {
		return err
	}
	var rows [][]string
	for _, r := range list {
		repair := ""
		if r.Repair.ID != 0 {
			repair = r.Repair.Number() + " " + r.Repair.Problem
		}
		rows = append(rows, []string{r.Tag, r.Type.Code, r.Type.Name, r.Serial, domain.PlaceLabel(r.Place), r.Where, r.Area, string(domain.DayOf(r.Since)), string(domain.DayOf(r.SeenAt)), string(r.Due), r.Condition, repair, string(r.Service), string(r.Bought), dec(r.Price), dec(r.Value), r.Note})
	}
	return c.CSV("assets.csv", []string{"tag", "type", "type name", "serial", "state", "place", "area", "there since", "last seen", "next check", "condition", "repair", "next service", "bought", "price", "book value", "note"}, rows)
}

func (h *handler) labels(c *web.Ctx) error {
	d, list, err := h.loadAssets(c)
	if err != nil {
		return err
	}
	d.Rows, d.Pager = web.Paginate(c, list, 60)
	return c.Render("labels", "Labels", d)
}

type assetForm struct {
	F                         *web.Form
	ID                        int64
	Types, Places, Conditions []web.Option
}

func (h *handler) newAssetForm(f *web.Form, id int64) (d assetForm, err error) {
	d = assetForm{F: f, ID: id, Conditions: options(domain.Conditions)}
	if d.Types, err = h.typeOptions(id != 0); err != nil {
		return d, err
	}
	d.Places, err = h.placeOptions()
	return d, err
}

func (h *handler) assetNew(c *web.Ctx) error {
	d, err := h.newAssetForm(web.NewForm(map[string]string{"condition": "Good"}), 0)
	if err != nil {
		return err
	}
	return c.Render("asset_form", "New asset", d)
}

func (h *handler) assetEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	a, err := h.svc.AssetDetail(id)
	if err != nil {
		return err
	}
	d, err := h.newAssetForm(web.NewForm(map[string]string{"tag": a.Tag, "type_id": web.IDString(a.TypeID), "serial": a.Serial, "bought": string(a.Bought), "price": dec(a.Price), "condition": a.Condition, "serviced": string(a.Serviced), "note": a.Note}), id)
	if err != nil {
		return err
	}
	return c.Render("asset_form", "Edit asset", d)
}

func (h *handler) assetSave(c *web.Ctx) error {
	id, err := optionalID(c)
	if err != nil {
		return err
	}
	f := c.Form()
	a := domain.Asset{
		Meta:      store.Meta{ID: id},
		Tag:       f.Text("tag", "Tag", 20, true),
		TypeID:    f.ID("type_id", "Type", true),
		Serial:    f.Text("serial", "Serial number", 60, false),
		Bought:    domain.DayOf(f.Date("bought", "Bought", false)),
		Price:     f.Float("price", "Price", 0, 1e9, false),
		Condition: f.Choice("condition", "Condition", options(domain.Conditions), true),
		Serviced:  domain.DayOf(f.Date("serviced", "Last service", false)),
		Note:      f.Text("note", "Note", 1000, false),
	}
	place, placeID := "", int64(0)
	if id == 0 {
		place, placeID = domain.ParsePlace(f.Text("to", "Place", 30, true))
	}
	if f.OK() {
		if id == 0 {
			id, err = h.svc.AddAsset(c.Actor(), a, place, placeID)
		} else {
			err = h.svc.UpdateAsset(c.Actor(), a)
		}
		if err == nil {
			return c.Redirect(fmt.Sprintf("/equipment/%d", id), "ok", "Asset saved.")
		}
		if !f.Absorb(err) {
			return err
		}
		id = a.ID
	}
	d, err := h.newAssetForm(f, id)
	if err != nil {
		return err
	}
	return c.RenderInvalid("asset_form", "Asset", d)
}

func (h *handler) assetShow(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := h.svc.AssetDetail(id)
	if err != nil {
		return err
	}
	depots, err := h.depotOptions()
	if err != nil {
		return err
	}
	return c.Render("asset", v.Tag, struct {
		domain.AssetView
		F      *web.Form
		Depots []web.Option
	}{v, web.NewForm(nil), depots})
}

func (h *handler) found(c *web.Ctx) error {
	return act(c, "The asset is in the depot again.", func(id int64, f *web.Form) (string, error) {
		depot, reason := f.ID("depot_id", "Depot", true), f.Text("reason", "Reason", 300, true)
		if !f.OK() {
			return "", formFault(f)
		}
		return fmt.Sprintf("/equipment/%d", id), h.svc.Found(c.Actor(), id, depot, reason)
	})
}

func (h *handler) scrap(c *web.Ctx) error {
	return reasoned(c, "Asset written off.", "/equipment/%d", func(id int64, reason string) error { return h.svc.Scrap(c.Actor(), id, reason) })
}

// oneAsset is a page with a form about one asset.
type oneAsset struct {
	F       *web.Form
	Asset   domain.AssetView
	Options []web.Option
	More    []web.Option
}

func (h *handler) moveForm(c *web.Ctx) error {
	return h.movePage(c, web.NewForm(map[string]string{"on": string(domain.Today()), "to": c.Query("to")}))
}

func (h *handler) movePage(c *web.Ctx, f *web.Form) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	d := oneAsset{F: f}
	if d.Asset, err = h.svc.AssetDetail(id); err != nil {
		return err
	}
	if d.Options, err = h.placeOptions(); err != nil {
		return err
	}
	if !f.OK() {
		return c.RenderInvalid("move_form", "Plan a move", d)
	}
	return c.Render("move_form", "Plan a move", d)
}

func (h *handler) movePlan(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	place, placeID := domain.ParsePlace(f.Text("to", "Destination", 30, true))
	m := domain.Move{AssetID: id, To: place, ToID: placeID, On: domain.DayOf(f.Date("on", "Day", true)), Carrier: f.Text("carrier", "Carrier", 100, false), Reason: f.Text("reason", "Reason", 300, false)}
	if f.OK() {
		id, err := h.svc.PlanMove(c.Actor(), m)
		if err == nil {
			return c.Redirect(fmt.Sprintf("/moves/%d", id), "ok", "Move planned.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return h.movePage(c, f)
}

func (h *handler) checkForm(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := h.svc.AssetDetail(id)
	if err != nil {
		return err
	}
	values := map[string]string{"result": domain.Seen, "working": "on", "condition": v.Condition}
	if v.Place == domain.AtOutlet {
		values["outlet_id"] = web.IDString(v.PlaceID)
	}
	return h.checkPage(c, web.NewForm(values))
}

func (h *handler) checkPage(c *web.Ctx, f *web.Form) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	d := oneAsset{F: f, More: options(domain.Conditions)}
	if d.Asset, err = h.svc.AssetDetail(id); err != nil {
		return err
	}
	if d.Options, err = h.shopOptions(); err != nil {
		return err
	}
	if !f.OK() {
		return c.RenderInvalid("check_form", "Check", d)
	}
	return c.Render("check_form", "Check", d)
}

// readCheck reads a check from the page or from the API.
func readCheck(f *web.Form) domain.Check {
	x := domain.Check{
		OutletID: f.ID("outlet_id", "Shop", true),
		Result:   f.Choice("result", "Result", []web.Option{{Value: domain.Seen}, {Value: domain.NotFound}}, true),
		Working:  f.Bool("working"),
		HasTemp:  f.Get("temp") != "",
		Temp:     f.Float("temp", "Temperature", -60, 60, false),
		HasOwn:   f.Get("own") != "",
		Own:      f.Float("own", "Own goods", 0, 100, false),
		Note:     f.Text("note", "Note", 1000, false),
	}
	x.Condition = f.Choice("condition", "Condition", options(domain.Conditions), x.Result != domain.NotFound)
	return x
}

func checkMessage(x domain.Check, repair int64) string {
	msg := "Check stored."
	if x.Pending {
		msg = "Check stored. It does not fit the records, so a manager decides."
	}
	if repair != 0 {
		msg += " A repair was opened."
	}
	return msg
}

func (h *handler) checkSave(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	x := readCheck(f)
	x.AssetID = id
	if f.OK() {
		x, repair, err := h.svc.AddCheck(c.Actor(), x)
		if err == nil {
			return c.Redirect(fmt.Sprintf("/equipment/%d", id), "ok", checkMessage(x, repair))
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return h.checkPage(c, f)
}

func (h *handler) repairForm(c *web.Ctx) error { return h.repairPage(c, web.NewForm(nil)) }

func (h *handler) repairPage(c *web.Ctx, f *web.Form) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	d := oneAsset{F: f, Options: options(domain.Problems)}
	if d.Asset, err = h.svc.AssetDetail(id); err != nil {
		return err
	}
	if !f.OK() {
		return c.RenderInvalid("repair_form", "Report a fault", d)
	}
	return c.Render("repair_form", "Report a fault", d)
}

func (h *handler) repairOpen(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	x := domain.Repair{AssetID: id, Problem: f.Choice("problem", "Problem", options(domain.Problems), true), Detail: f.Text("detail", "Detail", 1000, false), Urgent: f.Bool("urgent")}
	if f.OK() {
		id, err := h.svc.OpenRepair(c.Actor(), x)
		if err == nil {
			return c.Redirect(fmt.Sprintf("/repairs/%d", id), "ok", "Repair opened.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return h.repairPage(c, f)
}
