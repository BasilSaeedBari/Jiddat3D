package routes

import (
	"html"
	"net/http"
	"net/mail"
	"os"
	"path/filepath"
	"strings"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"jiddat3d/internal/compiler"
	"jiddat3d/internal/mailer"
)

func RegisterPublicRoutes(app core.App) {
	app.OnServe().BindFunc(func(e *core.ServeEvent) error {
		// Wire up instant 3D model slicer and reactive quotation routes
		RegisterSlicerRoutes(app, e)
		
		e.Router.POST("/api/newsletter/subscribe", func(c *core.RequestEvent) error {
			email := strings.TrimSpace(c.Request.FormValue("email"))
			source := strings.TrimSpace(c.Request.FormValue("source"))

			if email == "" {
				return c.HTML(http.StatusBadRequest, `<div class="text-red-700 text-xs mt-2 font-semibold">Email is required.</div>`)
			}
			parsed, err := mail.ParseAddress(email)
			if err != nil || parsed.Address != email {
				return c.HTML(http.StatusBadRequest, `<div class="text-red-700 text-xs mt-2 font-semibold">Please enter a valid email address.</div>`)
			}

			if existing, _ := app.FindFirstRecordByFilter("subscribers", "email = {:email}", dbx.Params{"email": email}); existing != nil {
				return c.HTML(http.StatusOK, `<div class="text-purple text-xs mt-2 font-semibold">You are already subscribed. Thanks!</div>`)
			}

			collection, err := app.FindCollectionByNameOrId("subscribers")
			if err != nil {
				app.Logger().Error("Failed to find subscribers collection: " + err.Error())
				return c.HTML(http.StatusInternalServerError, `<div class="text-red-700 text-xs mt-2 font-semibold">Internal server error.</div>`)
			}

			record := core.NewRecord(collection)
			record.Set("email", email)
			record.Set("active", true)
			record.Set("source", source)

			if err := app.Save(record); err != nil {
				app.Logger().Error("Failed to save subscriber: " + err.Error())
				return c.HTML(http.StatusInternalServerError, `<div class="text-red-700 text-xs mt-2 font-semibold">Could not complete subscription. Please try again.</div>`)
			}

			return c.HTML(http.StatusOK, `<div class="text-whatsapp font-bold text-xs mt-2">Subscribed. We will keep you updated.</div>`)
		})

		e.Router.POST("/api/contact/submit", func(c *core.RequestEvent) error {
			name := strings.TrimSpace(c.Request.FormValue("name"))
			contactMethod := strings.TrimSpace(c.Request.FormValue("contact_method"))
			subject := strings.TrimSpace(c.Request.FormValue("subject"))
			message := strings.TrimSpace(c.Request.FormValue("message"))

			if name == "" || contactMethod == "" || message == "" {
				return c.HTML(http.StatusBadRequest, `<div class="p-4 bg-red-50 border border-red-300 text-red-800 rounded-xl text-sm font-semibold">Please fill in all required fields.</div>`)
			}

			collection, err := app.FindCollectionByNameOrId("contact_submissions")
			if err != nil {
				return c.HTML(http.StatusInternalServerError, `<div class="p-4 bg-red-50 border border-red-300 text-red-800 rounded-xl text-sm font-semibold">Internal server error.</div>`)
			}

			record := core.NewRecord(collection)
			record.Set("name", name)
			record.Set("contact_method", contactMethod)
			record.Set("subject", subject)
			record.Set("message", message)
			record.Set("status", "new")

			if err := app.Save(record); err != nil {
				return c.HTML(http.StatusInternalServerError, `<div class="p-4 bg-red-50 border border-red-300 text-red-800 rounded-xl text-sm font-semibold">Failed to save inquiry.</div>`)
			}

			// Fire and forget email notification, logging failures
			go func() {
				if err := mailer.SendContactNotification(name, contactMethod, subject, message); err != nil {
					app.Logger().Error("Failed to send contact notification email: " + err.Error())
				}
			}()

			return c.HTML(http.StatusOK, `<div class="p-8 text-center bg-sage/40 border border-whatsapp/30 rounded-card space-y-2"><h3 class="font-serif font-bold text-2xl text-plum">Message received</h3><p class="text-sm text-plum leading-relaxed">Thank you, `+html.EscapeString(name)+`. Our Karachi workshop will reply via WhatsApp or email soon.</p></div>`)
		})
		
		// Serve static assets from ui/static
		e.Router.GET("/static/{path...}", func(c *core.RequestEvent) error {
			path := strings.TrimPrefix(c.Request.URL.Path, "/static/")
			if strings.HasSuffix(strings.ToLower(path), ".mjs") {
				c.Response.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			} else if strings.HasSuffix(strings.ToLower(path), ".glb") {
				c.Response.Header().Set("Content-Type", "model/gltf-binary")
			}
			http.ServeFile(c.Response, c.Request, filepath.Join("ui", "static", path))
			return nil
		})

		// Serve Service Worker from root
		e.Router.GET("/sw.js", func(c *core.RequestEvent) error {
			http.ServeFile(c.Response, c.Request, filepath.Join("ui", "static", "sw.js"))
			return nil
		})

		// Explicit detail routes
		e.Router.GET("/blog/{slug}", func(c *core.RequestEvent) error {
			return serveContentDetail(app, c, "blog", "blog_detail.html")
		})
		e.Router.GET("/projects/{slug}", func(c *core.RequestEvent) error {
			return serveContentDetail(app, c, "project", "project_detail.html")
		})
		e.Router.GET("/learn/{slug}", func(c *core.RequestEvent) error {
			return serveContentDetail(app, c, "learn", "learn_detail.html")
		})
		e.Router.GET("/products/{slug}", func(c *core.RequestEvent) error {
			return serveProductDetail(app, c)
		})
		e.Router.GET("/printers/{slug}", func(c *core.RequestEvent) error {
			return serveProductDetail(app, c)
		})
		e.Router.GET("/workshops/{slug}", func(c *core.RequestEvent) error {
			return serveWorkshopDetail(app, c)
		})

		// Catch-all route for static pages and top-level dynamic pages
		e.Router.GET("/{path...}", func(c *core.RequestEvent) error {
			reqPath := c.Request.URL.Path

			// Ignore API and Admin UI requests so PocketBase handles them normally
			if strings.HasPrefix(reqPath, "/api/") || strings.HasPrefix(reqPath, "/_/") {
				return c.Next()
			}

			if reqPath == "/" {
				reqPath = "/home"
			}

			// 1. Try to serve exact path or {path}.html from pb_public
			if info, err := os.Stat(filepath.Join("pb_public", reqPath)); err == nil && !info.IsDir() {
				http.ServeFile(c.Response, c.Request, filepath.Join("pb_public", reqPath))
				return nil
			}
			if info, err := os.Stat(filepath.Join("pb_public", reqPath+".html")); err == nil && !info.IsDir() {
				http.ServeFile(c.Response, c.Request, filepath.Join("pb_public", reqPath+".html"))
				return nil
			}

			// 2. Dynamic page render
			rawPath := strings.TrimPrefix(reqPath, "/")
			siteMap := loadSiteMap(app)
			if rawPath == "find-my-printer" || rawPath == "quiz" {
				return serveNotFound(c, siteMap)
			}
			pageName := resolvePageAlias(rawPath)
			data := compiler.TemplateData{
				Site: siteMap,
				List: loadPageList(app, pageName),
			}

			htmlOut, err := compiler.RenderTemplate(pageName+".html", data)
			if err == nil {
				return c.HTML(http.StatusOK, htmlOut)
			}

			app.Logger().Error("Template render error for " + pageName + ": " + err.Error())
			return serveNotFound(c, siteMap)
		})

		return e.Next()
	})
}

func resolvePageAlias(name string) string {
	switch name {
	case "printers":
		return "products"
	case "schools-and-universities":
		return "schools"
	case "fyp", "print-service":
		return "print_service"
	case "parts":
		return "filament"
	case "courses":
		return "workshops"
	default:
		return name
	}
}

func loadSiteMap(app core.App) map[string]any {
	siteSettings, _ := app.FindFirstRecordByFilter("site_settings", "1=1")
	siteMap := make(map[string]any)
	if siteSettings != nil {
		siteMap = siteSettings.PublicExport()
	}
	if _, ok := siteMap["whatsapp_business_number"]; !ok || siteMap["whatsapp_business_number"] == "" {
		siteMap["whatsapp_business_number"] = "923001318112"
	}
	return siteMap
}

func loadPageList(app core.App, pageName string) []map[string]any {
	var listData []map[string]any
	switch pageName {
	case "blog", "projects", "learn":
		cType := pageName
		if pageName == "projects" {
			cType = "project"
		}
		records, _ := app.FindRecordsByFilter("content", "type = {:type} && published = true", "-published_at", 100, 0, dbx.Params{"type": cType})
		for _, r := range records {
			listData = append(listData, r.PublicExport())
		}
	case "products":
		records, _ := app.FindRecordsByFilter("products", "active = true", "-created", 100, 0)
		for _, r := range records {
			listData = append(listData, r.PublicExport())
		}
	}
	return listData
}

func serveContentDetail(app core.App, c *core.RequestEvent, cType, tmplName string) error {
	siteMap := loadSiteMap(app)
	slug := c.Request.PathValue("slug")
	record, _ := app.FindFirstRecordByFilter("content", "type = {:type} && slug = {:slug} && published = true", dbx.Params{"type": cType, "slug": slug})
	if record == nil {
		return serveNotFound(c, siteMap)
	}

	data := compiler.TemplateData{
		Site:   siteMap,
		Record: record.PublicExport(),
	}
	if bodyStr, ok := data.Record["body"].(string); ok {
		rendered, _ := compiler.RenderMarkdown(bodyStr)
		data.Body = compiler.SafeHTML(rendered)
	}

	htmlOut, err := compiler.RenderTemplate(tmplName, data)
	if err != nil {
		app.Logger().Error("Template render error for " + tmplName + ": " + err.Error())
		return serveNotFound(c, siteMap)
	}
	return c.HTML(http.StatusOK, htmlOut)
}

func serveProductDetail(app core.App, c *core.RequestEvent) error {
	siteMap := loadSiteMap(app)
	slug := strings.ToLower(strings.TrimSpace(c.Request.PathValue("slug")))

	var recMap map[string]any
	var pageTitle string

	switch slug {
	case "hypercube-200":
		pageTitle = "HyperCube 200×200×200 CoreXY 3D Printer"
		recMap = map[string]any{
			"name":         "HyperCube 200×200×200",
			"slug":         "hypercube-200",
			"subtitle":     "Open-frame CoreXY · 200 × 200 × 200 mm",
			"status":       "Available now",
			"status_class": "text-whatsapp bg-sage/45",
			"is_dev":       false,
			"summary":      "Aluminum extrusion CoreXY 3D printer powered by an Arduino Mega 2560 with a 2004 LCD and 12V PSU. Ships without a heated bed; an optional heated bed add-on is available for +Rs 6,000.",
			"price_label":  "Rs 68,000",
			"price_note":   "Heated bed add-on: +Rs 6,000 (Rs 74,000 total) · Prepaid (IBFT / Raast)",
			"image_main":   "/static/img/machines/hypercube-200-front.jpg",
			"image_alt":    "HyperCube 200×200×200 open-frame CoreXY 3D printer",
			"image_second": "/static/img/machines/hypercube-200-angle.jpg",
			"image_note":    "Photos cleaned up and background removed from real HyperCube units.",
			"has_3d_viewer": true,
			"specs": []map[string]string{
				{"label": "Model", "value": "HyperCube 200×200×200"},
				{"label": "Build volume", "value": "200 × 200 × 200 mm"},
				{"label": "Controller", "value": "Arduino Mega 2560"},
				{"label": "Display", "value": "2004 LCD"},
				{"label": "Power supply", "value": "12V PSU"},
				{"label": "Heated bed", "value": "Not included (add-on available for +Rs 6,000)"},
				{"label": "Price", "value": "Rs 68,000 (Rs 74,000 with heated bed add-on)"},
			},
			"wa_text": "Hi Jiddat3D, I'd like to ask about the HyperCube 200x200x200 (Rs 68,000, or +Rs 6,000 with heated bed).",
		}
	case "jxy2-300":
		pageTitle = "JXY2-300 CoreXY 3D Printer (Under Construction)"
		recMap = map[string]any{
			"name":         "JXY2-300",
			"slug":         "jxy2-300",
			"subtitle":     "CoreXY Version 2 · 300 × 300 × 300 mm",
			"status":       "Under construction",
			"status_class": "text-purple bg-plum-mist",
			"is_dev":       true,
			"summary":      "Our next-generation sheet metal CoreXY 3D printer is currently under construction in Karachi. Below are CAD views of the design.",
			"price_label":  "Rs 75,000",
			"price_note":   "Fixed target price · Currently under construction · Prepaid (IBFT / Raast)",
			"image_main":   "/static/img/machines/jxy2-300-cad-front.jpg",
			"image_alt":    "CAD model of JXY2-300 sheet metal CoreXY 3D printer — front isometric view",
			"image_second": "/static/img/machines/jxy2-300-cad-rear.jpg",
			"image_note":   "CAD renders of the JXY2-300 sheet metal design (still under construction).",
			"specs": []map[string]string{
				{"label": "Model", "value": "JXY2-300 (CoreXY Version 2)"},
				{"label": "Status", "value": "Under construction (in development)"},
				{"label": "Build volume", "value": "300 × 300 × 300 mm"},
				{"label": "Construction", "value": "Sheet metal"},
				{"label": "Price", "value": "Rs 75,000 (fixed)"},
			},
			"wa_text": "Hi Jiddat3D, I'd like updates on the JXY2-300 (CoreXY Version 2, Rs 75,000) currently under construction.",
		}
	default:
		// Public site currently lists only HyperCube 200 and JXY2-300 (DB records and admin routes remain intact).
		return serveNotFound(c, siteMap)
	}

	data := compiler.TemplateData{
		Title:  pageTitle,
		Site:   siteMap,
		Record: recMap,
	}

	htmlOut, err := compiler.RenderTemplate("product_detail.html", data)
	if err != nil {
		app.Logger().Error("Template render error for product_detail.html: " + err.Error())
		return serveNotFound(c, siteMap)
	}
	return c.HTML(http.StatusOK, htmlOut)
}

func serveWorkshopDetail(app core.App, c *core.RequestEvent) error {
	siteMap := loadSiteMap(app)
	slug := strings.ToLower(strings.TrimSpace(c.Request.PathValue("slug")))

	var tmplName string
	var pageTitle string
	var pageDesc string

	switch slug {
	case "habib-cad-2026":
		tmplName = "workshop_habib_cad_2026.html"
		pageTitle = "Habib University — CAD & Mechanical Design Workshop"
		pageDesc = "Three-day open-source SolidCraft CAD & Mechanical Design workshop hosted with Takhleeq Office at Habib University, Karachi."
	case "heuser-cs-crp-2026":
		tmplName = "workshop_heuser_2026.html"
		pageTitle = "Heuser College CS CRP (2026) — Programming & Logical Problem Solving"
		pageDesc = "60-hour dual-cohort computer science and AI-era engineering course for AS-Level students at Heuser College, Karachi."
	case "heuser-cs-crp-2025":
		tmplName = "workshop_heuser_2025.html"
		pageTitle = "Heuser College CS CRP (2025) — Programming & Logical Problem Solving"
		pageDesc = "60-hour deep vertical Python, raylib-py 2D game dev, NASA APIs, SQLite, and Flask IRC course at Heuser College, Karachi."
	default:
		return serveNotFound(c, siteMap)
	}

	data := compiler.TemplateData{
		Title:       pageTitle,
		Description: pageDesc,
		Site:        siteMap,
	}

	htmlOut, err := compiler.RenderTemplate(tmplName, data)
	if err != nil {
		app.Logger().Error("Template render error for " + tmplName + ": " + err.Error())
		return serveNotFound(c, siteMap)
	}
	return c.HTML(http.StatusOK, htmlOut)
}

func serveNotFound(c *core.RequestEvent, siteMap map[string]any) error {
	html404, _ := compiler.RenderTemplate("404.html", compiler.TemplateData{Site: siteMap})
	return c.HTML(http.StatusNotFound, html404)
}
