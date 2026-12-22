// Command cooler-and-display-asset-tracker knows which shop holds each cooler
// and display of a brand.
package main

import (
	"log"

	"zenvosoft.com/cooler-and-display-asset-tracker/internal/domain"
	"zenvosoft.com/cooler-and-display-asset-tracker/internal/handlers"
	"zenvosoft.com/cooler-and-display-asset-tracker/internal/platform/auth"
	"zenvosoft.com/cooler-and-display-asset-tracker/internal/platform/web"
	"zenvosoft.com/cooler-and-display-asset-tracker/ui"
)

func main() {
	app, err := web.New(web.Config{
		Name:    "Cooler and Display Asset Tracker",
		Tagline: "Which shop holds each asset",
		Accent:  "#155e75",
		Port:    8144,
		RoleNames: map[string]string{
			auth.Viewer:     "Reader",
			auth.Operator:   "Field and depot staff",
			auth.Supervisor: "Equipment manager",
		},
		Nav: []web.NavItem{
			{Label: "Overview", Path: "/dashboard", Role: auth.Viewer},
			{Label: "Scan a tag", Path: "/scan", Role: auth.Viewer},
			{Label: "Assets", Path: "/equipment", Role: auth.Viewer},
			{Label: "Shops", Path: "/shops", Role: auth.Viewer},
			{Label: "Moves", Path: "/moves", Role: auth.Viewer},
			{Label: "Checks", Path: "/checks", Role: auth.Viewer},
			{Label: "Repairs", Path: "/repairs", Role: auth.Viewer},
			{Label: "Use in shops", Path: "/use", Role: auth.Viewer},
			{Label: "Fleet and cost", Path: "/fleet", Role: auth.Viewer},
			{Label: "Types and depots", Path: "/types", Role: auth.Viewer},
			{Label: "Settings", Path: "/settings", Role: auth.Supervisor},
		},
		Templates: ui.Templates,
		Static:    ui.Static,
	})
	if err != nil {
		log.Fatal(err)
	}
	svc := domain.New(app.DB, app.Audit)
	handlers.Register(app, svc)
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
