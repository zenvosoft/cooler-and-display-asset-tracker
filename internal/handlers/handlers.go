// Package handlers connects HTTP routes to the asset service.
package handlers

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"zenvosoft.com/cooler-and-display-asset-tracker/internal/domain"
	"zenvosoft.com/cooler-and-display-asset-tracker/internal/platform/auth"
	"zenvosoft.com/cooler-and-display-asset-tracker/internal/platform/fault"
	"zenvosoft.com/cooler-and-display-asset-tracker/internal/platform/store"
	"zenvosoft.com/cooler-and-display-asset-tracker/internal/platform/web"
)

type handler struct{ svc *domain.Service }

// Register adds every route of the application.
func Register(app *web.App, svc *domain.Service) {
	h := &handler{svc: svc}

	app.Page("GET /dashboard", auth.Viewer, h.home)
	app.Page("GET /scan", auth.Viewer, h.scan)

	app.Page("GET /equipment", auth.Viewer, h.assetList)
	app.Page("GET /equipment.csv", auth.Viewer, h.assetCSV)
	app.Page("GET /labels", auth.Viewer, h.labels)
	app.Page("GET /equipment/new", auth.Supervisor, h.assetNew)
	app.Page("POST /equipment/new", auth.Supervisor, h.assetSave)
	app.Page("GET /equipment/import", auth.Supervisor, h.importForm("assets"))
	app.Page("POST /equipment/import", auth.Supervisor, h.importFile("assets"))
	app.Page("GET /equipment/{id}", auth.Viewer, h.assetShow)
	app.Page("GET /equipment/{id}/edit", auth.Supervisor, h.assetEdit)
	app.Page("POST /equipment/{id}/edit", auth.Supervisor, h.assetSave)
	app.Page("GET /equipment/{id}/move", auth.Operator, h.moveForm)
	app.Page("POST /equipment/{id}/move", auth.Operator, h.movePlan)
	app.Page("GET /equipment/{id}/check", auth.Operator, h.checkForm)
	app.Page("POST /equipment/{id}/check", auth.Operator, h.checkSave)
	app.Page("GET /equipment/{id}/repair", auth.Operator, h.repairForm)
	app.Page("POST /equipment/{id}/repair", auth.Operator, h.repairOpen)
	app.Page("POST /equipment/{id}/found", auth.Supervisor, h.found)
	app.Page("POST /equipment/{id}/scrap", auth.Supervisor, h.scrap)

	app.Page("GET /shops", auth.Viewer, h.shopList)
	app.Page("GET /shops.csv", auth.Viewer, h.shopCSV)
	app.Page("GET /shops/new", auth.Operator, h.shopNew)
	app.Page("POST /shops/new", auth.Operator, h.shopSave)
	app.Page("GET /shops/import", auth.Supervisor, h.importForm("shops"))
	app.Page("POST /shops/import", auth.Supervisor, h.importFile("shops"))
	app.Page("GET /shops/{id}", auth.Viewer, h.shopShow)
	app.Page("GET /shops/{id}/edit", auth.Operator, h.shopEdit)
	app.Page("POST /shops/{id}/edit", auth.Operator, h.shopSave)
	app.Page("POST /shops/{id}/erase", auth.Supervisor, h.shopErase)

	app.Page("GET /moves", auth.Viewer, h.moveList)
	app.Page("GET /moves.csv", auth.Viewer, h.moveCSV)
	app.Page("GET /moves/{id}", auth.Viewer, h.moveShow)
	app.Page("GET /moves/{id}/note", auth.Operator, h.moveNote)
	app.Page("POST /moves/{id}/load", auth.Operator, h.moveLoad)
	app.Page("POST /moves/{id}/arrive", auth.Operator, h.moveArrive)
	app.Page("POST /moves/{id}/fail", auth.Operator, h.moveFail)
	app.Page("POST /moves/{id}/cancel", auth.Operator, h.moveCancel)

	app.Page("GET /checks", auth.Viewer, h.checkList)
	app.Page("POST /checks/{id}/decide", auth.Supervisor, h.checkDecide)

	app.Page("GET /repairs", auth.Viewer, h.repairList)
	app.Page("GET /repairs.csv", auth.Viewer, h.repairCSV)
	app.Page("GET /repairs/{id}", auth.Viewer, h.repairShow)
	app.Page("POST /repairs/{id}/start", auth.Operator, h.repairStart)
	app.Page("POST /repairs/{id}/finish", auth.Operator, h.repairFinish)
	app.Page("POST /repairs/{id}/cancel", auth.Operator, h.repairCancel)

	app.Page("GET /use", auth.Viewer, h.use)
	app.Page("GET /use.csv", auth.Viewer, h.useCSV)
	app.Page("GET /sales/import", auth.Operator, h.importForm("sales"))
	app.Page("POST /sales/import", auth.Operator, h.importFile("sales"))
	app.Page("GET /fleet", auth.Viewer, h.fleet)
	app.Page("GET /fleet.csv", auth.Viewer, h.fleetCSV)

	app.Page("GET /types", auth.Viewer, h.typeList)
	app.Page("GET /types/new", auth.Supervisor, h.typeForm)
	app.Page("POST /types/new", auth.Supervisor, h.typeSave)
	app.Page("GET /types/{id}/edit", auth.Supervisor, h.typeForm)
	app.Page("POST /types/{id}/edit", auth.Supervisor, h.typeSave)
	app.Page("GET /depots/new", auth.Supervisor, h.depotForm)
	app.Page("POST /depots/new", auth.Supervisor, h.depotSave)
	app.Page("GET /depots/{id}/edit", auth.Supervisor, h.depotForm)
	app.Page("POST /depots/{id}/edit", auth.Supervisor, h.depotSave)
	app.Page("GET /settings", auth.Supervisor, h.settings)
	app.Page("POST /settings", auth.Supervisor, h.settingsSave)

	app.API("GET /api/v1/assets", auth.Viewer, h.apiAssets)
	app.API("GET /api/v1/asset", auth.Viewer, h.apiAsset)
	app.API("POST /api/v1/checks", auth.Operator, h.apiCheck)
	app.API("POST /api/v1/sales", auth.Operator, h.apiSales)
}

// formFault turns the errors of a small form into one message.
func formFault(f *web.Form) error {
	msgs := make([]string, 0, len(f.Errors))
	for _, m := range f.Errors {
		msgs = append(msgs, m)
	}
	sort.Strings(msgs)
	return fault.Invalid("", "%s", strings.Join(msgs, " "))
}

func options(list []string) (out []web.Option) {
	for _, x := range list {
		out = append(out, web.Option{Value: x, Label: x})
	}
	return out
}

func places() (out []web.Option) {
	for _, x := range domain.Places {
		out = append(out, web.Option{Value: x, Label: domain.PlaceLabel(x)})
	}
	return out
}

// dec prints a number with two decimals at most.
func dec(v float64) string { return web.FormatFloat(math.Round(v*100)/100 + 0) }

// optionalID returns the id in the path, or zero on a page for a new record.
func optionalID(c *web.Ctx) (int64, error) {
	if c.R.PathValue("id") == "" {
		return 0, nil
	}
	return c.PathID()
}

// act runs an action of a small form and goes to the page that do returns.
func act(c *web.Ctx, message string, do func(id int64, f *web.Form) (string, error)) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	to, err := do(id, f)
	if err == nil && !f.OK() {
		err = formFault(f)
	}
	if err != nil {
		return err
	}
	return c.Redirect(to, "ok", message)
}

// reasoned runs an action that needs nothing but a reason.
func reasoned(c *web.Ctx, message, to string, do func(id int64, reason string) error) error {
	return act(c, message, func(id int64, f *web.Form) (string, error) {
		reason := f.Text("reason", "Reason", 300, true)
		if !f.OK() {
			return "", formFault(f)
		}
		return fmt.Sprintf(to, id), do(id, reason)
	})
}

func (h *handler) home(c *web.Ctx) error {
	d, err := h.svc.Home()
	if err != nil {
		return err
	}
	var chart []web.Point
	for _, p := range domain.Places {
		if n := d.Places[p]; n > 0 {
			chart = append(chart, web.Point{Label: domain.PlaceLabel(p), Value: float64(n), Text: fmt.Sprint(n)})
		}
	}
	return c.Render("work", "Overview", struct {
		domain.Home
		Chart []web.Point
	}{d, chart})
}

// scan opens the page for a tag that was typed or read by a scanner.
func (h *handler) scan(c *web.Ctx) error {
	f := web.NewForm(map[string]string{"tag": c.Query("tag"), "to": c.Query("to")})
	if c.Query("tag") != "" {
		a, err := h.svc.ByTag(c.Query("tag"))
		if err == nil {
			to := fmt.Sprintf("/equipment/%d", a.ID)
			if c.Query("to") == "check" && c.User.Can(auth.Operator) {
				to += "/check"
			}
			return c.Redirect(to, "", "")
		}
		if !f.Absorb(err) {
			return err
		}
		return c.RenderInvalid("scan", "Scan a tag", f)
	}
	return c.Render("scan", "Scan a tag", f)
}

func (h *handler) settings(c *web.Ctx) error {
	x, err := h.svc.Settings()
	if err != nil {
		return err
	}
	return c.Render("settings", "Settings", web.NewForm(map[string]string{"company": x.Company, "contact": x.Contact, "currency": x.Currency, "check_days": fmt.Sprint(x.CheckDays), "own_share": dec(x.OwnShare), "repair_days": fmt.Sprint(x.RepairDays), "terms": x.Terms}))
}

func (h *handler) settingsSave(c *web.Ctx) error {
	f := c.Form()
	x := domain.Settings{
		Company:    f.Text("company", "Owner", 120, true),
		Contact:    f.Text("contact", "Contact", 200, false),
		Currency:   strings.ToUpper(f.Text("currency", "Currency", 3, true)),
		CheckDays:  int(f.Int("check_days", "Days between checks", 1, 1000, true)),
		OwnShare:   f.Float("own_share", "Own goods", 0, 100, true),
		RepairDays: int(f.Int("repair_days", "Days for a repair", 1, 365, true)),
		Terms:      f.Text("terms", "Terms", 5000, false),
	}
	if f.OK() {
		err := h.svc.SaveSettings(c.Actor(), x)
		if err == nil {
			return c.Redirect("/settings", "ok", "Settings saved.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("settings", "Settings", f)
}

type recordForm struct {
	F     *web.Form
	ID    int64
	Kinds []web.Option
}

func (h *handler) typeList(c *web.Ctx) error {
	types, err := h.svc.Types()
	if err != nil {
		return err
	}
	depots, err := h.svc.Depots()
	if err != nil {
		return err
	}
	return c.Render("types", "Types and depots", struct {
		Types  []domain.Type
		Depots []domain.Depot
	}{types, depots})
}

func (h *handler) typeForm(c *web.Ctx) error {
	id, err := optionalID(c)
	if err != nil {
		return err
	}
	f := web.NewForm(map[string]string{"life": "7", "service": "12", "active": "on"})
	if id != 0 {
		list, err := h.svc.Types()
		if err != nil {
			return err
		}
		f = nil
		for _, x := range list {
			if x.ID == id {
				f = web.NewForm(map[string]string{"code": x.Code, "name": x.Name, "kind": x.Kind, "life": fmt.Sprint(x.Life), "service": fmt.Sprint(x.Service), "target": dec(x.Target), "cools": web.Checked(x.Cools), "max_temp": dec(x.MaxTemp), "active": web.Checked(x.Active)})
			}
		}
		if f == nil {
			return store.ErrNotFound
		}
	}
	return c.Render("type_form", "Type", recordForm{f, id, options(domain.Kinds)})
}

func (h *handler) typeSave(c *web.Ctx) error {
	id, err := optionalID(c)
	if err != nil {
		return err
	}
	f := c.Form()
	x := domain.Type{
		Meta:    store.Meta{ID: id},
		Code:    f.Text("code", "Code", 20, true),
		Name:    f.Text("name", "Name", 100, true),
		Kind:    f.Choice("kind", "Kind", options(domain.Kinds), true),
		Life:    int(f.Int("life", "Years of depreciation", 0, 50, false)),
		Service: int(f.Int("service", "Months between services", 0, 120, false)),
		Target:  f.Float("target", "Target", 0, 1e6, false),
		Cools:   f.Bool("cools"),
		MaxTemp: f.Float("max_temp", "Highest temperature", -60, 60, false),
		Active:  f.Bool("active"),
	}
	if f.OK() {
		err := h.svc.SaveType(c.Actor(), x)
		if err == nil {
			return c.Redirect("/types", "ok", "Type saved.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("type_form", "Type", recordForm{f, id, options(domain.Kinds)})
}

func (h *handler) depotForm(c *web.Ctx) error {
	id, err := optionalID(c)
	if err != nil {
		return err
	}
	f := web.NewForm(map[string]string{"active": "on"})
	if id != 0 {
		list, err := h.svc.Depots()
		if err != nil {
			return err
		}
		f = nil
		for _, x := range list {
			if x.ID == id {
				f = web.NewForm(map[string]string{"code": x.Code, "name": x.Name, "workshop": web.Checked(x.Workshop), "active": web.Checked(x.Active)})
			}
		}
		if f == nil {
			return store.ErrNotFound
		}
	}
	return c.Render("depot_form", "Depot", recordForm{F: f, ID: id})
}

func (h *handler) depotSave(c *web.Ctx) error {
	id, err := optionalID(c)
	if err != nil {
		return err
	}
	f := c.Form()
	x := domain.Depot{Meta: store.Meta{ID: id}, Code: f.Text("code", "Code", 20, true), Name: f.Text("name", "Name", 100, true), Workshop: f.Bool("workshop"), Active: f.Bool("active")}
	if f.OK() {
		err := h.svc.SaveDepot(c.Actor(), x)
		if err == nil {
			return c.Redirect("/types", "ok", "Depot saved.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("depot_form", "Depot", recordForm{F: f, ID: id})
}

func (h *handler) fleet(c *web.Ctx) error {
	list, cfg, err := h.svc.Fleets()
	if err != nil {
		return err
	}
	var chart []web.Point
	for _, x := range list {
		if x.Cost > 0 {
			chart = append(chart, web.Point{Label: x.Type.Label(), Value: x.CostEach(), Text: fmt.Sprintf("%.2f", x.CostEach())})
		}
	}
	return c.Render("fleet", "Fleet and cost", struct {
		Rows     []domain.Fleet
		Settings domain.Settings
		Chart    []web.Point
	}{list, cfg, chart})
}

func (h *handler) fleetCSV(c *web.Ctx) error {
	list, _, err := h.svc.Fleets()
	if err != nil {
		return err
	}
	var rows [][]string
	for _, x := range list {
		row := []string{x.Type.Code, x.Type.Name, x.Type.Kind}
		for _, p := range domain.Places {
			row = append(row, fmt.Sprint(x.Places[p]))
		}
		rows = append(rows, append(row, dec(x.Busy), dec(x.Value), fmt.Sprint(x.Repairs), dec(x.Cost), dec(x.CostEach())))
	}
	head := []string{"type", "name", "kind"}
	head = append(append(head, domain.Places...), "in shops % of 90 days", "book value", "repairs 365 days", "repair cost 365 days", "repair cost each")
	return c.CSV("fleet.csv", head, rows)
}

func (h *handler) use(c *web.Ctx) error {
	list, err := h.svc.Weakest()
	if err != nil {
		return err
	}
	x, err := h.svc.Settings()
	if err != nil {
		return err
	}
	rows, pager := web.Paginate(c, list, 50)
	return c.Render("use", "Use in shops", struct {
		Rows     []domain.Use
		Pager    web.Pager
		Settings domain.Settings
	}{rows, pager, x})
}

func (h *handler) useCSV(c *web.Ctx) error {
	list, err := h.svc.Weakest()
	if err != nil {
		return err
	}
	var rows [][]string
	for _, u := range list {
		row := []string{u.Outlet.Code, u.Outlet.Name, u.Outlet.Area, fmt.Sprint(u.Assets), dec(u.Value), dec(u.Target), "", fmt.Sprint(u.Months), ""}
		if u.Months > 0 {
			row[6] = dec(u.Average)
		}
		if u.Known {
			row[8] = dec(u.Percent)
		}
		rows = append(rows, row)
	}
	return c.CSV("use-in-shops.csv", []string{"shop", "name", "area", "assets", "book value", "target cases a month", "average cases a month", "months", "% of target"}, rows)
}

// importKind describes one of the three CSV imports.
type importKind struct {
	Title, Back, Hint string
	Columns           []string
	run               func(s *domain.Service, actor string, raw []byte) (int, error)
}

var imports = map[string]importKind{
	"assets": {"Import assets", "/equipment", "Every line adds a new asset. place is the code of a depot or a shop. type is the code of a type. Dates look like 2026-01-31, numbers use a decimal point. Leave a cell empty if you do not know it.", domain.AssetColumns, (*domain.Service).ImportAssets},
	"shops":  {"Import shops", "/shops", "A known code is changed, a new one is added. Empty cells change nothing.", domain.OutletColumns, (*domain.Service).ImportOutlets},
	"sales":  {"Import sales", "/use", "One line for a shop and a month, such as 2026-03, with the cases of your goods it bought or sold. A month that is already stored gets the new number.", domain.SaleColumns, (*domain.Service).ImportSales},
}

type importPage struct {
	importKind
	F *web.Form
}

func (h *handler) importForm(kind string) func(*web.Ctx) error {
	return func(c *web.Ctx) error {
		k := imports[kind]
		return c.Render("import", k.Title, importPage{k, web.NewForm(nil)})
	}
}

func (h *handler) importFile(kind string) func(*web.Ctx) error {
	return func(c *web.Ctx) error {
		k, f := imports[kind], c.Form()
		raw := []byte(f.Get("data"))
		if len(raw) == 0 {
			var err error
			if raw, err = c.Upload("file"); err != nil || len(raw) == 0 {
				f.Fail("data", "Choose a file or paste the lines.")
				return c.RenderInvalid("import", k.Title, importPage{k, f})
			}
		}
		n, err := k.run(h.svc, c.Actor(), raw)
		if err == nil {
			return c.Redirect(k.Back, "ok", fmt.Sprintf("Lines imported: %d.", n))
		}
		if !f.Absorb(err) {
			return err
		}
		return c.RenderInvalid("import", k.Title, importPage{k, f})
	}
}
