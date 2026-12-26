package routes

import (
	"fmt"
	"html/template"
	"io"
	"math"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"jiddat3d/internal/compiler"
	"jiddat3d/internal/slicer"
)

const (
	maxModelUploadBytes = 100 << 20 // 100 MB (supports high-poly sculpted STLs up to ~2M triangles)
	maxMultipartBytes   = maxModelUploadBytes + (2 << 20)
	maxMultipartMemory  = 32 << 20 // spill uploads >32 MB to temp file instead of doubling RAM
)

// RegisterSlicerRoutes wires up the server-side instant slicer and HTMX endpoints
func RegisterSlicerRoutes(app core.App, e *core.ServeEvent) {

	// 1. Full Page Route: /instant-quote
	e.Router.GET("/instant-quote", func(c *core.RequestEvent) error {
		cfg := getActiveSlicerConfig(app)
		filaments := getActiveFilaments(app)

		siteMap := map[string]any{
			"whatsapp_business_number": "923001318112",
		}
		if siteRec, err := app.FindFirstRecordByFilter("site_settings", "1=1"); err == nil && siteRec != nil {
			if num := siteRec.GetString("whatsapp_business_number"); num != "" {
				siteMap["whatsapp_business_number"] = num
			}
		}

		data := compiler.TemplateData{
			Title:       "Instant 3D Model Slicer & Quote | Jiddat3D Karachi",
			Description: "Upload your 3MF, OBJ, or STL 3D model for instant server-side slicing, print time calculation, and authentic rupee quotation from Jiddat3D Karachi.",
			Site:        siteMap,
			Record: map[string]any{
				"Config":    cfg,
				"Filaments": filaments,
			},
		}

		html, err := compiler.RenderTemplate("instant_quote.html", data)
		if err != nil {
			app.Logger().Error("Template render error for instant_quote.html: " + err.Error())
			return c.String(http.StatusInternalServerError, "Failed to render instant quote: "+err.Error())
		}

		return c.HTML(http.StatusOK, html)
	})

	// 2. Preemptive / Speculative Upload Endpoint: POST /api/instant-slice
	// Explicitly override PocketBase's 32 MB default BodyLimit middleware so large STLs up to 100 MB succeed.
	e.Router.POST("/api/instant-slice", func(c *core.RequestEvent) error {
		c.Request.Body = http.MaxBytesReader(c.Response, c.Request.Body, maxMultipartBytes)
		if err := c.Request.ParseMultipartForm(maxMultipartMemory); err != nil {
			return c.HTML(http.StatusRequestEntityTooLarge, renderErrorCard("File too large. Maximum supported upload is 100MB."))
		}
		if c.Request.MultipartForm != nil {
			defer c.Request.MultipartForm.RemoveAll()
		}

		file, header, err := c.Request.FormFile("model")
		if err != nil {
			return c.HTML(http.StatusBadRequest, renderErrorCard("No 3D model file received. Please select a .3mf, .obj, or .stl file."))
		}
		defer file.Close()

		filename := header.Filename
		ext := strings.ToLower(filepath.Ext(filename))
		if ext != ".3mf" && ext != ".obj" && ext != ".stl" {
			return c.HTML(http.StatusBadRequest, renderErrorCard("Unsupported file extension ("+ext+"). Please upload a .3mf, .obj, or .stl file."))
		}

		// Determine exact uploaded size via Seek without duplicating up to 100MB into a second buffer.
		fileSize, err := file.Seek(0, io.SeekEnd)
		if err != nil {
			return c.HTML(http.StatusInternalServerError, renderErrorCard("Failed to inspect uploaded 3D model size."))
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return c.HTML(http.StatusInternalServerError, renderErrorCard("Failed to reset uploaded 3D model stream."))
		}
		if fileSize <= 0 {
			return c.HTML(http.StatusBadRequest, renderErrorCard("Uploaded file is empty. Please select a valid .3mf, .obj, or .stl file."))
		}
		if fileSize > maxModelUploadBytes {
			return c.HTML(http.StatusRequestEntityTooLarge, renderErrorCard(fmt.Sprintf("File is %.1f MB. Maximum supported upload is 100MB.", float64(fileSize)/(1024*1024))))
		}

		// Parse 3D Geometry directly from multipart.File (implements io.ReaderAt)
		rawMesh, err := slicer.ParseModel(filename, file, fileSize)
		if err != nil {
			return c.HTML(http.StatusBadRequest, renderErrorCard("Could not parse 3D mesh: "+err.Error()))
		}

		// Load Slicer Configuration from Admin Settings
		cfg := getActiveSlicerConfig(app)
		filaments := getActiveFilaments(app)

		// Determine filament (default is White Basic PLA)
		filamentID := c.Request.FormValue("filament")
		chosenFilament := filaments[0] // fallback
		for _, f := range filaments {
			if f.ID == filamentID || (filamentID == "" && f.IsDefault) {
				chosenFilament = f
				break
			}
		}

		// Allow optional infill override from form
		if infillStr := c.Request.FormValue("infill"); infillStr != "" {
			if infillVal, err := strconv.ParseFloat(infillStr, 64); err == nil && infillVal >= 5 && infillVal <= 100 {
				cfg.InfillPercentage = infillVal
			}
		}

		scale := parseScaleFactor(c.Request.FormValue("scale"))
		scaledMesh := scaleMeshStats(*rawMesh, scale)

		// Run Slicing & LayerInvoice Calculation
		result := slicer.SliceAndCalculate(scaledMesh, chosenFilament, cfg)

		// Render the reactive HTMX Result Partial (preserving raw unscaled mesh for lossless rescaling)
		return c.HTML(http.StatusOK, renderQuoteResultHTML(result, *rawMesh, scale, filaments, getWhatsAppNumber(app)))
	}).Bind(apis.BodyLimit(maxMultipartBytes))

	// 3. Reactive Recalculation Endpoint: POST /api/recalculate-quote
	e.Router.POST("/api/recalculate-quote", func(c *core.RequestEvent) error {
		if err := c.Request.ParseForm(); err != nil {
			return c.HTML(http.StatusBadRequest, renderErrorCard("Invalid parameters."))
		}

		// Rebuild and validate unscaled Mesh from hidden inputs
		sizeX, ok1 := parseNonNegFloat(c.Request.FormValue("mesh_size_x"))
		sizeY, ok2 := parseNonNegFloat(c.Request.FormValue("mesh_size_y"))
		sizeZ, ok3 := parseNonNegFloat(c.Request.FormValue("mesh_size_z"))
		volCm3, ok4 := parseNonNegFloat(c.Request.FormValue("mesh_vol_cm3"))
		areaCm2, ok5 := parseNonNegFloat(c.Request.FormValue("mesh_area_cm2"))
		triCount, errTri := strconv.Atoi(c.Request.FormValue("mesh_tri_count"))
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || errTri != nil || triCount < 0 {
			return c.HTML(http.StatusBadRequest, renderErrorCard("Invalid mesh parameters. Please re-upload your 3D model."))
		}
		filename := c.Request.FormValue("mesh_filename")
		format := c.Request.FormValue("mesh_format")

		rawMesh := slicer.MeshStats{
			Filename:       filename,
			Format:         format,
			SizeX:          sizeX,
			SizeY:          sizeY,
			SizeZ:          sizeZ,
			VolumeCm3:      volCm3,
			SurfaceAreaCm2: areaCm2,
			TriangleCount:  triCount,
		}

		cfg := getActiveSlicerConfig(app)
		filaments := getActiveFilaments(app)

		infillStr := c.Request.URL.Query().Get("infill")
		if infillStr == "" {
			infillStr = c.Request.FormValue("infill")
		}
		if infillStr != "" {
			if infillVal, err := strconv.ParseFloat(infillStr, 64); err == nil && infillVal >= 5 && infillVal <= 100 {
				cfg.InfillPercentage = infillVal
			}
		}

		scaleStr := c.Request.URL.Query().Get("scale")
		if scaleStr == "" {
			scaleStr = c.Request.FormValue("scale")
		}
		scale := parseScaleFactor(scaleStr)

		filamentID := c.Request.URL.Query().Get("filament")
		if filamentID == "" {
			filamentID = c.Request.FormValue("filament")
		}
		chosenFilament := filaments[0]
		for _, f := range filaments {
			if f.ID == filamentID {
				chosenFilament = f
				break
			}
		}

		scaledMesh := scaleMeshStats(rawMesh, scale)
		result := slicer.SliceAndCalculate(scaledMesh, chosenFilament, cfg)
		return c.HTML(http.StatusOK, renderQuoteResultHTML(result, rawMesh, scale, filaments, getWhatsAppNumber(app)))
	})
}

func parseScaleFactor(s string) float64 {
	if s == "" {
		return 1.0
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0.01 || v > 1000 {
		return 1.0
	}
	return v
}

func scaleMeshStats(raw slicer.MeshStats, scale float64) slicer.MeshStats {
	if math.Abs(scale-1.0) < 1e-6 {
		return raw
	}
	scaled := raw
	scaled.SizeX = raw.SizeX * scale
	scaled.SizeY = raw.SizeY * scale
	scaled.SizeZ = raw.SizeZ * scale
	scaled.SurfaceAreaCm2 = raw.SurfaceAreaCm2 * scale * scale
	scaled.VolumeCm3 = raw.VolumeCm3 * scale * scale * scale
	return scaled
}

func parseNonNegFloat(s string) (float64, bool) {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1e7 {
		return 0, false
	}
	return v, true
}

func getWhatsAppNumber(app core.App) string {
	if siteRec, err := app.FindFirstRecordByFilter("site_settings", "1=1"); err == nil && siteRec != nil {
		if num := strings.TrimPrefix(strings.TrimSpace(siteRec.GetString("whatsapp_business_number")), "+"); num != "" {
			return num
		}
	}
	return "923001318112"
}

func getActiveSlicerConfig(app core.App) slicer.SlicerConfig {
	cfg := slicer.DefaultSlicerConfig()

	rec, err := app.FindFirstRecordByFilter("slicer_settings", "active = true")
	if err == nil && rec != nil {
		if tMult := rec.GetFloat("time_multiplier"); tMult > 0 {
			cfg.TimeMultiplier = tMult
		}
		if wMult := rec.GetFloat("weight_multiplier"); wMult > 0 {
			cfg.WeightMultiplier = wMult
		}
		if rate := rec.GetInt("machine_hourly_rate"); rate > 0 {
			cfg.MachineHourlyRate = int64(rate)
		}
		if labor := rec.GetInt("labor_overhead"); labor >= 0 {
			cfg.LaborOverhead = int64(labor)
		}
		if elec := rec.GetInt("electricity_hourly"); elec >= 0 {
			cfg.ElectricityHourly = int64(elec)
		}
		if fail := rec.GetInt("failure_rate_pct"); fail >= 0 {
			cfg.FailureRatePct = int64(fail)
		}
		if profit := rec.GetInt("profit_multiplier_pct"); profit >= 0 {
			cfg.ProfitMultiplierPct = int64(profit)
		}
		if defPrice := rec.GetInt("default_filament_price"); defPrice > 0 {
			cfg.DefaultFilamentPrice = int64(defPrice)
		}
		if name := rec.GetString("name"); name != "" {
			cfg.Name = name
		}
	}

	return cfg
}

func getActiveFilaments(app core.App) []slicer.FilamentProfile {
	defaults := slicer.DefaultFilaments()

	records, err := app.FindRecordsByFilter("filament_types", "active = true", "price_per_gram", 20, 0)
	if err != nil || len(records) == 0 {
		return defaults
	}

	var list []slicer.FilamentProfile
	for _, rec := range records {
		list = append(list, slicer.FilamentProfile{
			ID:           rec.Id,
			Name:         rec.GetString("name"),
			Material:     rec.GetString("material"),
			ColorName:    rec.GetString("color_name"),
			ColorHex:     rec.GetString("color_hex"),
			DensityGCm3:  rec.GetFloat("density_g_cm3"),
			PricePerGram: int64(rec.GetInt("price_per_gram")),
			IsDefault:    rec.GetBool("is_default"),
		})
	}

	if len(list) == 0 {
		return defaults
	}
	return list
}

func renderErrorCard(message string) string {
	return fmt.Sprintf(`
		<div class="rounded-card p-6 bg-red-50 border border-red-200 text-red-900 space-y-2">
			<div class="font-serif font-bold text-lg text-red-900">Could not slice this file</div>
			<p class="text-sm leading-relaxed">%s</p>
			<p class="text-xs text-red-800/80">Make sure the file is under 100 MB, is a valid .3mf, .obj, or .stl model, and isn&rsquo;t corrupted. You can also send it directly on WhatsApp.</p>
		</div>
	`, template.HTMLEscapeString(message))
}

func scaleLabel(scale float64) string {
	switch {
	case math.Abs(scale-10.0) < 0.05:
		return "cm (10x)"
	case math.Abs(scale-25.4) < 0.05:
		return "in (25.4x)"
	case math.Abs(scale-100.0) < 0.05:
		return "100x"
	default:
		return "mm (1x)"
	}
}

func renderQuoteResultHTML(res slicer.SlicedQuoteResult, rawMesh slicer.MeshStats, scale float64, filaments []slicer.FilamentProfile, waNumber string) string {
	infillPct := int(math.Round(res.Config.InfillPercentage))
	preset := res.Config.Preset
	scaleStr := strconv.FormatFloat(scale, 'f', -1, 64)

	whatsappMsg := fmt.Sprintf(
		"Assalam o Alaikum Jiddat3D! I just used your instant server slicer (%s) for my model: %s\n"+
			"• Dimensions: %.1f x %.1f x %.1f mm (Scale: %s)\n"+
			"• Filament: %s [%.1fg, %d%% %s infill]\n"+
			"• Estimated Print Time: %s\n"+
			"• Instant Quote: Rs %d (Prepaid)\n"+
			"I want to proceed with this print!",
		preset.Name,
		res.Mesh.Filename,
		res.Mesh.SizeX, res.Mesh.SizeY, res.Mesh.SizeZ, scaleLabel(scale),
		res.Filament.Name, res.BufferedGrams, infillPct, preset.InfillPattern,
		res.FormattedTime,
		res.FinalPrice,
	)

	waURL := "https://wa.me/" + url.PathEscape(waNumber) + "?text=" + url.QueryEscape(whatsappMsg)
	escapedFilamentIDQuery := url.QueryEscape(res.Filament.ID)

	// Warn if model is suspiciously tiny (e.g. exported in inches/cm/meters instead of mm)
	unitHintBanner := ""
	maxDim := math.Max(res.Mesh.SizeX, math.Max(res.Mesh.SizeY, res.Mesh.SizeZ))
	if maxDim > 0 && maxDim < 5.0 && math.Abs(scale-1.0) < 1e-6 {
		unitHintBanner = fmt.Sprintf(`
			<div class="mt-4 p-3.5 rounded-xl bg-plum-mist/70 border border-lavender text-xs text-plum flex items-start gap-2.5">
				<span class="font-bold text-purple shrink-0">Units</span>
				<p class="leading-relaxed">Very small dimensions detected (<strong>%.2f &times; %.2f &times; %.2f mm</strong>). STL files don&rsquo;t embed units &mdash; if exported in inches, cm, or meters, pick a scale below.</p>
			</div>
		`, res.Mesh.SizeX, res.Mesh.SizeY, res.Mesh.SizeZ)
	}

	buildVolBanner := ""
	if res.ExceedsBuildVolume || res.Mesh.SizeX > 200 || res.Mesh.SizeY > 200 || res.Mesh.SizeZ > 200 {
		buildVolBanner = fmt.Sprintf(`
			<div class="mt-4 p-3.5 rounded-xl bg-pink/40 border border-pink text-xs text-plum flex items-start gap-2.5">
				<span class="font-bold shrink-0">Size warning</span>
				<p class="leading-relaxed">This model (<strong>%.1f &times; %.1f &times; %.1f mm</strong>) is larger than <strong>200 &times; 200 &times; 200 mm</strong>. Message us on WhatsApp and we can talk about splitting the model or printing options.</p>
			</div>
		`, res.Mesh.SizeX, res.Mesh.SizeY, res.Mesh.SizeZ)
	}

	// Build Filament Radio Options HTML
	filamentRadios := ""
	for _, f := range filaments {
		checked := ""
		activeClasses := "border-line bg-ivory hover:border-purple"
		if f.ID == res.Filament.ID {
			checked = "checked"
			activeClasses = "border-purple bg-plum-mist/70 ring-1 ring-purple"
		}

		filamentRadios += fmt.Sprintf(`
			<label class="p-3 rounded-xl border cursor-pointer transition-all flex items-center justify-between text-xs focus-within:ring-2 focus-within:ring-purple %s">
				<div class="flex items-center gap-2.5">
					<input type="radio" name="filament" value="%s" %s
						hx-post="/api/recalculate-quote"
						hx-include="#recalc-params"
						hx-target="#quote-result"
						class="accent-purple">
					<div>
						<div class="font-bold text-plum flex items-center gap-1.5">
							<span class="w-2.5 h-2.5 rounded-full inline-block border border-plum/20" style="background-color: %s;"></span>
							<span>%s</span>
						</div>
						<div class="text-[11px] text-ink-muted">%s</div>
					</div>
				</div>
				<span class="text-xs font-bold text-purple">Rs %d/g</span>
			</label>
		`, activeClasses, template.HTMLEscapeString(f.ID), checked, template.HTMLEscapeString(f.ColorHex), template.HTMLEscapeString(f.Name), template.HTMLEscapeString(f.Material), f.PricePerGram)
	}

	return fmt.Sprintf(`
	<div class="space-y-6" id="quote-card">

		<!-- Hidden unscaled params for lossless reactive HTMX recalculations -->
		<form id="recalc-params">
			<input type="hidden" name="mesh_filename" value="%s">
			<input type="hidden" name="mesh_format" value="%s">
			<input type="hidden" name="mesh_size_x" value="%.10g">
			<input type="hidden" name="mesh_size_y" value="%.10g">
			<input type="hidden" name="mesh_size_z" value="%.10g">
			<input type="hidden" name="mesh_vol_cm3" value="%.10g">
			<input type="hidden" name="mesh_area_cm2" value="%.10g">
			<input type="hidden" name="mesh_tri_count" value="%d">
			<input type="hidden" name="infill" value="%d">
			<input type="hidden" name="scale" value="%s">
		</form>

		<!-- Model Dimensions Card -->
		<div class="rounded-card p-6 bg-white border border-line shadow-soft">
			<div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 border-b border-line pb-4 mb-4">
				<div class="flex items-center gap-3">
					<div class="w-10 h-10 rounded-xl bg-sky/60 text-plum flex items-center justify-center text-xs font-bold shrink-0">
						3D
					</div>
					<div>
						<div class="font-serif font-bold text-lg text-plum line-clamp-1">%s</div>
						<div class="text-xs text-ink-muted">%s &middot; %d triangles</div>
					</div>
				</div>
				<span class="inline-flex items-center px-3 py-1 rounded-full bg-sage/50 text-plum text-xs font-bold self-start sm:self-auto">
					Geometry checked
				</span>
			</div>

			<!-- Bounding Dimensions -->
			<div class="grid grid-cols-3 gap-3 text-center">
				<div class="p-3 rounded-xl bg-ivory border border-line/80">
					<span class="text-xs text-ink-muted block">Width (X)</span>
					<span class="text-sm font-bold text-plum tabular-nums">%.1f mm</span>
				</div>
				<div class="p-3 rounded-xl bg-ivory border border-line/80">
					<span class="text-xs text-ink-muted block">Depth (Y)</span>
					<span class="text-sm font-bold text-plum tabular-nums">%.1f mm</span>
				</div>
				<div class="p-3 rounded-xl bg-ivory border border-line/80">
					<span class="text-xs text-ink-muted block">Height (Z)</span>
					<span class="text-sm font-bold text-plum tabular-nums">%.1f mm</span>
				</div>
			</div>
			%s
			%s

			<!-- Interactive Unit / Scale Selector -->
			<div class="mt-5 pt-4 border-t border-line">
				<div class="flex items-center justify-between mb-2 text-xs">
					<span class="font-bold text-plum">Model units / scale</span>
					<span class="font-bold text-purple">%s</span>
				</div>
				<div class="grid grid-cols-4 gap-2 text-xs">
					<button type="button"
						hx-post="/api/recalculate-quote?scale=1&infill=%d&filament=%s"
						hx-include="#recalc-params"
						hx-target="#quote-result"
						class="py-2 px-2 rounded-lg border text-center transition-colors %s">
						mm (1&times;)
					</button>
					<button type="button"
						hx-post="/api/recalculate-quote?scale=10&infill=%d&filament=%s"
						hx-include="#recalc-params"
						hx-target="#quote-result"
						class="py-2 px-2 rounded-lg border text-center transition-colors %s">
						cm (10&times;)
					</button>
					<button type="button"
						hx-post="/api/recalculate-quote?scale=25.4&infill=%d&filament=%s"
						hx-include="#recalc-params"
						hx-target="#quote-result"
						class="py-2 px-2 rounded-lg border text-center transition-colors %s">
						in (25.4&times;)
					</button>
					<button type="button"
						hx-post="/api/recalculate-quote?scale=100&infill=%d&filament=%s"
						hx-include="#recalc-params"
						hx-target="#quote-result"
						class="py-2 px-2 rounded-lg border text-center transition-colors %s">
						100&times;
					</button>
				</div>
			</div>
		</div>

		<!-- Estimate & Controls Card -->
		<div class="rounded-card p-6 bg-white border border-line shadow-soft space-y-6">

			<div class="flex flex-wrap items-center justify-between gap-2 pb-4 border-b border-line text-xs text-ink-muted">
				<span class="font-bold text-plum">%s</span>
				<span>%.2f mm layers &middot; %d walls &middot; %.0f/%.0f/%.0f mm/s &middot; %.0f mm/s&sup2;</span>
			</div>

			<div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
				<div class="p-5 rounded-xl bg-sky/35 space-y-1">
					<span class="text-xs font-bold text-plum/80">Estimated print time</span>
					<div class="text-3xl font-serif font-bold text-plum tabular-nums">%s</div>
					<p class="text-xs text-ink-body leading-snug pt-1">
						%d layers at %.2f mm (incl. warm-up &amp; Z-hop)
					</p>
				</div>

				<div class="p-5 rounded-xl bg-lilac/35 space-y-1">
					<span class="text-xs font-bold text-plum/80">Filament needed</span>
					<div class="text-3xl font-serif font-bold text-plum tabular-nums">%.1fg</div>
					<p class="text-xs text-ink-body leading-snug pt-1">
						%d walls + %d%% %s infill (%s, flow %.3f)
					</p>
				</div>
			</div>

			<!-- Infill Density Selector -->
			<div class="p-4 rounded-xl bg-ivory border border-line">
				<div class="flex items-center justify-between mb-2 text-xs">
					<label class="font-bold text-plum">Infill density (%s)</label>
					<span class="font-bold text-purple tabular-nums">%d%%</span>
				</div>
				<div class="grid grid-cols-4 gap-2 text-xs">
					<button type="button"
						hx-post="/api/recalculate-quote?infill=10&filament=%s&scale=%s"
						hx-include="#recalc-params"
						hx-target="#quote-result"
						class="py-2 px-2 rounded-lg border text-center transition-colors %s">
						10%%
					</button>
					<button type="button"
						hx-post="/api/recalculate-quote?infill=20&filament=%s&scale=%s"
						hx-include="#recalc-params"
						hx-target="#quote-result"
						class="py-2 px-2 rounded-lg border text-center transition-colors %s">
						20%%
					</button>
					<button type="button"
						hx-post="/api/recalculate-quote?infill=40&filament=%s&scale=%s"
						hx-include="#recalc-params"
						hx-target="#quote-result"
						class="py-2 px-2 rounded-lg border text-center transition-colors %s">
						40%%
					</button>
					<button type="button"
						hx-post="/api/recalculate-quote?infill=100&filament=%s&scale=%s"
						hx-include="#recalc-params"
						hx-target="#quote-result"
						class="py-2 px-2 rounded-lg border text-center transition-colors %s">
						100%%
					</button>
				</div>
			</div>

			<!-- Material Selector -->
			<div>
				<div class="flex items-center justify-between mb-2 text-xs">
					<span class="font-bold text-plum">Choose filament</span>
					<span class="text-ink-muted">Default: White Basic PLA</span>
				</div>
				<div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
					%s
				</div>
			</div>

			<!-- Price Breakdown (matches calculator.go) -->
			<div class="border-t border-line pt-5 space-y-2.5">
				<div class="flex items-center justify-between text-xs text-ink-body">
					<span>Filament (%.1fg incl. buffer @ Rs %d/g)</span>
					<span class="tabular-nums font-semibold">Rs %d</span>
				</div>
				<div class="flex items-center justify-between text-xs text-ink-body">
					<span>Machine time (%.1f hrs incl. buffer @ Rs %d/hr)</span>
					<span class="tabular-nums font-semibold">Rs %d</span>
				</div>
				<div class="flex items-center justify-between text-xs text-ink-body">
					<span>Bench prep</span>
					<span class="tabular-nums font-semibold">Rs %d</span>
				</div>
				<div class="flex items-center justify-between text-xs text-ink-body">
					<span>Electricity (%.1f hrs @ Rs %d/hr)</span>
					<span class="tabular-nums font-semibold">Rs %d</span>
				</div>
				<div class="flex items-center justify-between text-xs text-ink-body">
					<span>Failure allowance (%d%%)</span>
					<span class="tabular-nums font-semibold">Rs %d</span>
				</div>
				<div class="flex items-center justify-between text-xs text-ink-body">
					<span>Margin (%d%%)</span>
					<span class="tabular-nums font-semibold">Rs %d</span>
				</div>

				<div class="p-5 rounded-xl bg-lavender/45 flex items-center justify-between mt-3 gap-4">
					<div>
						<span class="text-xs font-bold text-plum/80 block">Estimated total</span>
						<span class="text-3xl font-serif font-bold text-plum tabular-nums">Rs %d</span>
						<span class="text-[11px] text-plum/80 block mt-0.5">Rounded to nearest Rs 10 (min Rs 150)</span>
					</div>
					<div class="text-right text-xs text-plum shrink-0">
						<span class="font-bold block">Estimate only</span>
						<span>Confirmed on WhatsApp</span>
					</div>
				</div>

				<div class="pt-2">
					<a href="%s" target="_blank" rel="noopener noreferrer" class="btn-whatsapp w-full py-3.5 text-sm">
						<svg class="w-5 h-5 fill-current shrink-0" viewBox="0 0 24 24" aria-hidden="true"><path d="M17.472 14.382c-.297-.149-1.758-.867-2.03-.967-.273-.099-.471-.148-.67.15-.197.297-.767.966-.94 1.164-.173.199-.347.223-.644.075-.297-.15-1.255-.463-2.39-1.475-.883-.788-1.48-1.761-1.653-2.059-.173-.297-.018-.458.13-.606.134-.133.298-.347.446-.52.149-.174.198-.298.298-.497.099-.198.05-.371-.025-.52-.075-.149-.669-1.612-.916-2.207-.242-.579-.487-.5-.669-.51a12.8 12.8 0 0 0-.57-.01c-.198 0-.52.074-.792.372-.272.297-1.04 1.016-1.04 2.479 0 1.462 1.065 2.875 1.213 3.074.149.198 2.096 3.2 5.077 4.487.709.306 1.262.489 1.694.625.712.227 1.36.195 1.871.118.571-.085 1.758-.719 2.006-1.413.248-.694.248-1.289.173-1.413-.074-.124-.272-.198-.57-.347m-5.421 7.403h-.004a9.87 9.87 0 0 1-5.031-1.378l-.361-.214-3.741.982.998-3.648-.235-.374a9.86 9.86 0 0 1-1.51-5.26c.001-5.45 4.436-9.884 9.888-9.884 2.64 0 5.122 1.03 6.988 2.898a9.825 9.825 0 0 1 2.893 6.994c-.003 5.45-4.437 9.884-9.885 9.884m8.413-18.297A11.815 11.815 0 0 0 12.05 0C5.495 0 .16 5.335.157 11.892c0 2.096.547 4.142 1.588 5.945L.057 24l6.305-1.654a11.882 11.882 0 0 0 5.683 1.448h.005c6.554 0 11.89-5.335 11.893-11.893a11.821 11.821 0 0 0-3.48-8.413Z"/></svg>
						<span>Confirm this quote on WhatsApp</span>
					</a>
					<p class="text-xs text-center text-ink-muted mt-2">
						This price is an estimate that we confirm on WhatsApp before printing.
					</p>
				</div>
			</div>
		</div>
	</div>
	`,
		template.HTMLEscapeString(rawMesh.Filename),
		template.HTMLEscapeString(rawMesh.Format),
		rawMesh.SizeX, rawMesh.SizeY, rawMesh.SizeZ,
		rawMesh.VolumeCm3, rawMesh.SurfaceAreaCm2,
		rawMesh.TriangleCount,
		infillPct,
		scaleStr,

		template.HTMLEscapeString(res.Mesh.Filename),
		template.HTMLEscapeString(res.Mesh.Format),
		res.Mesh.TriangleCount,

		res.Mesh.SizeX, res.Mesh.SizeY, res.Mesh.SizeZ,
		unitHintBanner,
		buildVolBanner,

		scaleLabel(scale),
		infillPct, escapedFilamentIDQuery, getScaleBtnClass(scale, 1.0),
		infillPct, escapedFilamentIDQuery, getScaleBtnClass(scale, 10.0),
		infillPct, escapedFilamentIDQuery, getScaleBtnClass(scale, 25.4),
		infillPct, escapedFilamentIDQuery, getScaleBtnClass(scale, 100.0),

		template.HTMLEscapeString(preset.Name),
		res.Config.LayerHeightMm, res.Config.WallPerimeters,
		preset.OuterWallSpeedMmS, preset.InnerWallSpeedMmS, preset.SparseInfillSpeedMmS,
		preset.DefaultAccelMmS2,

		res.FormattedTime,
		res.LayerCount, res.Config.LayerHeightMm,

		res.BufferedGrams,
		res.Config.WallPerimeters, infillPct, template.HTMLEscapeString(preset.InfillPattern), template.HTMLEscapeString(res.Filament.Name), res.Filament.FlowRatio,

		template.HTMLEscapeString(preset.InfillPattern),
		infillPct,

		escapedFilamentIDQuery, scaleStr, getInfillBtnClass(res.Config.InfillPercentage, 10),
		escapedFilamentIDQuery, scaleStr, getInfillBtnClass(res.Config.InfillPercentage, 20),
		escapedFilamentIDQuery, scaleStr, getInfillBtnClass(res.Config.InfillPercentage, 40),
		escapedFilamentIDQuery, scaleStr, getInfillBtnClass(res.Config.InfillPercentage, 100),

		filamentRadios,

		res.BufferedGrams, res.Filament.PricePerGram, res.RawFilamentCost,
		res.BufferedHours, res.Config.MachineHourlyRate, res.MachineTimeCost,
		res.LaborCost,
		res.BufferedHours, res.Config.ElectricityHourly, res.ElectricityCost,
		res.Config.FailureRatePct, res.FailureAllowance,
		res.Config.ProfitMultiplierPct, res.ProfitMarkup,

		res.FinalPrice,
		waURL,
	)
}

func getInfillBtnClass(currentInfill, targetInfill float64) string {
	if math.Abs(currentInfill-targetInfill) < 1.0 {
		return "bg-plum text-white border-plum font-bold"
	}
	return "bg-white text-plum border-line-strong hover:border-purple"
}

func getScaleBtnClass(currentScale, targetScale float64) string {
	if math.Abs(currentScale-targetScale) < 0.05 {
		return "bg-purple text-white border-purple font-bold"
	}
	return "bg-ivory text-plum border-line-strong hover:border-purple"
}
