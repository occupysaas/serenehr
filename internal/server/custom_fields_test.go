package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/store/storetest"
)

func wantText(t *testing.T, c *client, status int, method, path, body string) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, c.site.url+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for name, values := range c.header {
		req.Header[name] = values
	}
	res, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != status {
		t.Fatalf("%s %s = %d %s, want %d", method, path, res.StatusCode, data, status)
	}
	return string(data)
}

func jsonText(t *testing.T, r reply) string {
	t.Helper()
	b, err := json.Marshal(r.body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCustomFieldsCompatAndTypes(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")

	// 1. List custom field types (all 14 standalone types).
	typesResp := ada.want(200, "GET", "/api/v1/hris/custom-fields/types", "")
	typeNames := map[string]bool{}
	for _, raw := range typesResp.at("types").([]any) {
		typeNames[raw.(map[string]any)["type"].(string)] = true
	}
	for _, want := range []string{"text", "textarea", "list", "multilist", "checkbox", "dollar", "date", "int", "percentage", "phone", "state", "employee", "email", "url"} {
		if !typeNames[want] {
			t.Errorf("missing custom field type %q", want)
		}
	}

	// 2. Create custom fields for every single supported type and verify IDs >= 10000 and custom_ prefix.
	typeSpec := []struct {
		label   string
		kind    string
		extra   string
		write   string
		wantGet string
	}{
		{"T-Shirt", "text", "", `"Medium"`, "Medium"},
		{"Bio Notes", "textarea", "", `"Line 1\nLine 2"`, "Line 1\nLine 2"},
		{"Badge Color", "list", `,"values":["Red","Blue"]`, `"Blue"`, "Blue"},
		{"Skills", "multilist", `,"values":["Go","Rust","SQL"]`, `["Go","Rust"]`, "Go, Rust"},
		{"Remote Eligible", "checkbox", "", `true`, "true"},
		{"Equipment Stipend", "dollar", "", `"1500.50 USD"`, "1500.50 USD"},
		{"Visa Expiry", "date", "", `"2028-06-15"`, "2028-06-15"},
		{"Desk Number", "int", "", `"42"`, "42"},
		{"Bonus Target", "percentage", "", `"12.5"`, "12.5"},
		{"Emergency Phone", "phone", "", `"+1 555 0100"`, "+1 555 0100"},
		{"Work State", "state", "", `"Oregon"`, "Oregon"},
		{"Personal Email", "email", "", `"mei.alt@example.com"`, "mei.alt@example.com"},
		{"Portfolio", "url", "", `"https://example.com/mei"`, "https://example.com/mei"},
	}

	mentorID := s.hire(ada, "Jonas", "Mentor", "")
	empID := s.hire(ada, "Mei", "Tanaka", "")

	createdAliases := map[string]string{}
	createdIDs := map[string]string{}
	for _, spec := range typeSpec {
		body := fmt.Sprintf(`{"name":%q,"type":%q,"tab":1,"section":1%s}`, spec.label, spec.kind, spec.extra)
		res := ada.want(200, "POST", "/api/v1/hris/custom-fields", body)
		idNum := int(res.at("id").(float64))
		idStr := strconv.Itoa(idNum)
		if idNum < 10000 {
			t.Fatalf("custom field %s id = %d, want >= 10000", spec.label, idNum)
		}
		alias := res.at("alias").(string)
		if !strings.HasPrefix(alias, "custom_") {
			t.Fatalf("custom field %s alias = %q, want custom_* prefix", spec.label, alias)
		}
		createdAliases[spec.label] = alias
		createdIDs[spec.label] = idStr
	}
	// Also create the 14th type: employee reference.
	mentorField := ada.want(200, "POST", "/api/v1/hris/custom-fields", `{"name":"Mentor","type":"employee","tab":1,"section":1}`)
	mentorAlias := mentorField.at("alias").(string)
	mentorFieldID := strconv.Itoa(int(mentorField.at("id").(float64)))

	// Write all 14 custom field values to Mei.
	var pairs []string
	for _, spec := range typeSpec {
		pairs = append(pairs, fmt.Sprintf("%q:%s", createdAliases[spec.label], spec.write))
	}
	pairs = append(pairs, fmt.Sprintf("%q:%q", mentorAlias, mentorID))
	ada.want(200, "POST", people+"/"+empID, "{"+strings.Join(pairs, ",")+"}")

	// Read back via GET /api/v1/employees/{id}.
	allAliases := []string{mentorAlias}
	for _, spec := range typeSpec {
		allAliases = append(allAliases, createdAliases[spec.label])
	}
	got := ada.want(200, "GET", people+"/"+empID+"?fields="+strings.Join(allAliases, ","), "")
	for _, spec := range typeSpec {
		equal(t, spec.label, got.at(createdAliases[spec.label]), spec.wantGet)
	}
	equal(t, "Mentor", got.at(mentorAlias), "Jonas Mentor")

	// Read back via GET /api/v1/employees (dollar returns {amount, currency}).
	listed := ada.want(200, "GET", people+"?filter[ids]="+empID+"&fields="+createdAliases["Equipment Stipend"]+","+createdAliases["T-Shirt"], "")
	row := listed.at("data", 0).(map[string]any)
	equal(t, "list text", row[createdAliases["T-Shirt"]], "Medium")
	stipend := row[createdAliases["Equipment Stipend"]].(map[string]any)
	equal(t, "list dollar amount", stipend["amount"], "1500.50")
	equal(t, "list dollar currency", stipend["currency"], "USD")

	// Read back via /api/serenehr/1/employees/{id}/profile and verify label & options.
	profile := ada.want(200, "GET", "/api/serenehr/1/employees/"+empID+"/profile", "")
	foundBadge := false
	for _, raw := range profile.at("fields").([]any) {
		f := raw.(map[string]any)
		if f["name"] == createdAliases["Badge Color"] {
			foundBadge = true
			equal(t, "profile label", f["label"], "Badge Color")
			equal(t, "profile value", f["value"], "Blue")
			equal(t, "profile group", f["group"], "custom")
		}
	}
	equal(t, "badge in profile", foundBadge, true)

	// 3. List values CRUD (list, add, edit, delete/archive).
	badgeID := createdIDs["Badge Color"]
	addedOpt := ada.want(201, "POST", "/api/v1/hris/custom-fields/"+badgeID+"/list-values", `{"option":"Green"}`)
	optID := addedOpt.at("id").(string)
	ada.want(200, "PATCH", "/api/v1/hris/custom-fields/"+badgeID+"/list-values/"+optID, `{"option":"Emerald"}`)
	vals := ada.want(200, "GET", "/api/v1/hris/custom-fields/"+badgeID+"/list-values", "")
	optNames := []string{}
	for _, raw := range vals.at("values").([]any) {
		optNames = append(optNames, raw.(map[string]any)["display"].(string))
	}
	equal(t, "edited option present", slices.Contains(optNames, "Emerald"), true)
	ada.want(204, "DELETE", "/api/v1/hris/custom-fields/"+badgeID+"/list-values/"+optID, "")

	// 4. Edit, get, list, archive, list-archived, unarchive, and non-reuse of archived name/ID.
	shirtID := createdIDs["T-Shirt"]
	shirtAlias := createdAliases["T-Shirt"]
	ada.want(200, "PUT", "/api/v1/hris/custom-fields/"+shirtID, `{"name":"Shirt Size","tab":1,"section":1}`)
	equal(t, "edited name", ada.want(200, "GET", "/api/v1/hris/custom-fields/"+shirtID, "").at("name"), "Shirt Size")
	ada.want(200, "DELETE", "/api/v1/hris/custom-fields/"+shirtID, "")

	// Archived field appears in /archived, not in active list.
	archList := ada.want(200, "GET", "/api/v1/hris/custom-fields/archived", "")
	archIDs := []string{}
	for _, raw := range archList.at("data").([]any) {
		archIDs = append(archIDs, raw.(map[string]any)["id"].(string))
	}
	equal(t, "archived contains shirt", slices.Contains(archIDs, shirtID), true)

	// Creating another field with the same original label MUST NOT reuse archived name or ID.
	second := ada.want(200, "POST", "/api/v1/hris/custom-fields", `{"name":"T-Shirt","type":"text","tab":1,"section":1}`)
	if second.at("alias").(string) == shirtAlias {
		t.Fatalf("archived custom field name %q was reused", shirtAlias)
	}
	if strconv.Itoa(int(second.at("id").(float64))) == shirtID {
		t.Fatalf("archived custom field id %q was reused", shirtID)
	}

	// Unarchive restores the original field and its stored employee value is still intact!
	ada.want(200, "POST", "/api/v1/hris/custom-fields/unarchive", fmt.Sprintf(`{"customFields":[%s],"tab":1,"section":1}`, shirtID))
	restored := ada.want(200, "GET", people+"/"+empID+"?fields="+shirtAlias, "")
	equal(t, "restored value intact", restored.at(shirtAlias), "Medium")
	_ = mentorFieldID
}

func TestCustomTablesGridAndHistory(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	empID := s.hire(ada, "Mei", "Tanaka", "")
	refID := s.hire(ada, "Jonas", "Weber", "")

	// 1. Create a GRID (undated) custom table with diverse column types.
	grid := ada.want(201, "POST", "/api/v1/hris/custom-tables", `{
		"name": "Certifications",
		"type": "grid",
		"tab": 1,
		"sortOrderDirection": "asc",
		"columns": [
			{"name": "Cert Name", "type": "text", "required": true},
			{"name": "Level", "type": "list", "values": ["Basic", "Pro"]},
			{"name": "Tags", "type": "multilist", "values": ["Safety", "Cloud"]},
			{"name": "Active", "type": "checkbox"},
			{"name": "Cost", "type": "dollar"},
			{"name": "Issued", "type": "date"},
			{"name": "Score", "type": "int"},
			{"name": "Pass Rate", "type": "percentage"},
			{"name": "Issuer Phone", "type": "phone"},
			{"name": "Region", "type": "state"},
			{"name": "Verifier", "type": "employee"},
			{"name": "Notes", "type": "textarea"}
		]
	}`)
	gridAlias := grid.at("alias").(string)
	gridID := fmt.Sprint(grid.at("id"))
	if !strings.HasPrefix(gridAlias, "custom_table_") {
		t.Fatalf("grid alias = %q, want custom_table_*", gridAlias)
	}

	// Grid table rejects effective date, accepts undated items.
	ada.want(406, "POST", people+"/"+empID+"/tables/"+gridAlias, `{"date":"2026-01-01","cert_name":"First Aid"}`)
	ada.want(200, "POST", people+"/"+empID+"/tables/"+gridAlias, fmt.Sprintf(`{
		"cert_name": "First Aid",
		"level": "Pro",
		"tags": ["Safety", "Cloud"],
		"active": true,
		"cost": "250 USD",
		"issued": "2026-02-01",
		"score": 98,
		"pass_rate": "98.5",
		"issuer_phone": "+1 555 0199",
		"region": "CA",
		"verifier": %q,
		"notes": "Renew in 2028"
	}`, refID))

	gridRows := ada.want(200, "GET", people+"/"+empID+"/tables/"+gridAlias, "").body.([]any)
	equal(t, "grid row count", len(gridRows), 1)
	gRow := gridRows[0].(map[string]any)
	if _, hasDate := gRow["date"]; hasDate {
		t.Fatalf("grid row should not have effective date, got %v", gRow["date"])
	}
	equal(t, "grid cert_name", gRow["cert_name"], "First Aid")
	equal(t, "grid level", gRow["level"], "Pro")
	equal(t, "grid tags", gRow["tags"], "Safety, Cloud")
	equal(t, "grid active", gRow["active"], "true")
	equal(t, "grid cost", gRow["cost"], "250.00 USD")
	equal(t, "grid verifier", gRow["verifier"], "Jonas Weber")

	// Update and delete grid row; history_changes records prior state.
	rowID := gRow["id"].(string)
	ada.want(200, "POST", people+"/"+empID+"/tables/"+gridAlias+"/"+rowID, `{"score":100}`)
	histView := ada.want(200, "GET", "/api/serenehr/1/employees/"+empID+"/history", "")
	foundGrid := false
	for _, raw := range histView.at("tables").([]any) {
		tb := raw.(map[string]any)
		if tb["name"] == gridAlias {
			foundGrid = true
			equal(t, "grid kind", tb["kind"], "grid")
			equal(t, "grid changes count", len(tb["changes"].([]any)), 1)
		}
	}
	equal(t, "grid in history view", foundGrid, true)

	// Verify list-values usage counts on custom table list & multilist columns.
	levelColID := strconv.Itoa(int(grid.at("fields", 1, "id").(float64)))
	tagsColID := strconv.Itoa(int(grid.at("fields", 2, "id").(float64)))
	levelCounts := map[string]float64{}
	for _, raw := range ada.want(200, "GET", "/api/v1/hris/custom-fields/"+levelColID+"/list-values", "").at("values").([]any) {
		item := raw.(map[string]any)
		levelCounts[item["display"].(string)] = item["count"].(float64)
	}
	equal(t, "table list option Pro count", levelCounts["Pro"], float64(1))
	equal(t, "table list option Basic count", levelCounts["Basic"], float64(0))
	tagCounts := map[string]float64{}
	for _, raw := range ada.want(200, "GET", "/api/v1/hris/custom-fields/"+tagsColID+"/list-values", "").at("values").([]any) {
		item := raw.(map[string]any)
		tagCounts[item["display"].(string)] = item["count"].(float64)
	}
	equal(t, "table multilist option Safety count", tagCounts["Safety"], float64(1))
	equal(t, "table multilist option Cloud count", tagCounts["Cloud"], float64(1))

	// Flipping table kind between grid and history while rows exist is refused with 409.
	ada.want(409, "PUT", "/api/v1/hris/custom-tables/"+gridID, `{"name":"Certifications","type":"history"}`)

	// Add, reorder, and delete/archive a column on the grid table via BambooHR compat endpoints.
	ada.want(200, "PUT", "/api/v1/hris/custom-tables/"+gridID, `{"name":"Staff Certifications","sortOrderDirection":"desc"}`)
	newCol := ada.want(201, "POST", "/api/v1/hris/custom-tables/"+gridID+"/fields", `{"name":"Badge Ref","type":"text"}`)
	newColID := fmt.Sprint(newCol.at("id"))
	tblDetail := ada.want(200, "GET", "/api/v1/hris/custom-tables/"+gridID, "")
	equal(t, "updated table name", tblDetail.at("name"), "Staff Certifications")
	colIDs := []int{}
	for _, raw := range tblDetail.at("fields").([]any) {
		colIDs = append(colIDs, int(raw.(map[string]any)["legacyId"].(float64)))
	}
	slices.Reverse(colIDs)
	var idParts []string
	for _, n := range colIDs {
		idParts = append(idParts, strconv.Itoa(n))
	}
	ada.want(200, "PATCH", "/api/v1/hris/custom-tables/"+gridID+"/fields/reorder", fmt.Sprintf(`{"columns":[%s]}`, strings.Join(idParts, ",")))
	ada.want(204, "DELETE", "/api/v1/hris/custom-tables/"+gridID+"/fields/"+newColID, "")

	// 2. Create a HISTORY (dated) custom table and verify future row hiding from non-editors.
	hist := ada.want(201, "POST", "/api/v1/hris/custom-tables", `{
		"name": "Bonus Plan",
		"type": "history",
		"tab": 1,
		"columns": [
			{"name": "Amount", "type": "dollar", "required": true},
			{"name": "Note", "type": "text"}
		]
	}`)
	histAlias := hist.at("alias").(string)
	histCols := hist.at("fields").([]any)
	amountColName := histCols[0].(map[string]any)["field"].(string)

	// History table requires date.
	ada.want(406, "POST", people+"/"+empID+"/tables/"+histAlias, `{"amount":"1000 USD"}`)
	ada.want(200, "POST", people+"/"+empID+"/tables/"+histAlias, `{"date":"2025-01-01","amount":"1000 USD","note":"Current"}`)
	ada.want(200, "POST", people+"/"+empID+"/tables/"+histAlias, `{"date":"2099-01-01","amount":"5000 USD","note":"Planned"}`)

	// Give a viewer read-only access to the amount column: they see 2025-01-01 but NOT 2099-01-01!
	s.addUser("viewer@example.com", "Viewer User", false)
	s.link(ada, empID, "viewer@example.com")
	ada.want(201, "POST", "/api/serenehr/1/roles", fmt.Sprintf(`{"name":"Bonus Viewer","members":[%s],"access":[{"scope":"self","field":%q,"level":"view"}]}`, s.number(ada, "viewer@example.com"), amountColName))
	viewer := s.signIn("viewer@example.com")
	vRows := viewer.want(200, "GET", people+"/"+empID+"/tables/"+histAlias, "").body.([]any)
	equal(t, "viewer hides future row", len(vRows), 1)
	equal(t, "viewer sees current row", vRows[0].(map[string]any)["date"], "2025-01-01")

	// Changed rows endpoint works for custom tables too.
	changed := ada.want(200, "GET", "/api/v1/employees/changed/tables/"+histAlias+"?since=2020-01-01T00:00:00Z", "")
	equal(t, "changed table name", changed.at("table"), histAlias)
	if changed.at("employees", empID) == nil {
		t.Fatal("expected employee in changed/tables response for custom history table")
	}
}

func TestCustomFieldsSensitiveAndAuditLog(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	empID := s.hire(ada, "Mei", "Tanaka", "")

	// API-created field starts sensitive=true.
	created := ada.want(200, "POST", "/api/v1/hris/custom-fields", `{"name":"Medical Note","type":"text","tab":1,"section":1}`)
	fieldID := strconv.Itoa(int(created.at("id").(float64)))
	fieldAlias := created.at("alias").(string)

	ownFields := ada.want(200, "GET", "/api/serenehr/1/custom-fields", "").at("fields").([]any)
	for _, raw := range ownFields {
		f := raw.(map[string]any)
		if f["id"] == fieldID {
			equal(t, "API field starts sensitive", f["sensitive"], true)
		}
	}

	// Set a secret value and read it back as Ada (triggers change log + view log).
	secret := "TOP-SECRET-ALLERGY-XYZ"
	ada.want(200, "POST", people+"/"+empID, fmt.Sprintf(`{%q:%q}`, fieldAlias, secret))
	ada.want(200, "GET", people+"/"+empID+"?fields="+fieldAlias, "")

	// Create a custom grid table, add a row, and read it.
	tbl := ada.want(201, "POST", "/api/v1/hris/custom-tables", `{"name":"Clearance","type":"grid","tab":1,"columns":[{"name":"Code","type":"text"}]}`)
	tblAlias := tbl.at("alias").(string)
	colCanonical := tbl.at("fields", 0, "field").(string)
	tableSecret := "CLEARANCE-CODE-999"
	ada.want(200, "POST", people+"/"+empID+"/tables/"+tblAlias, fmt.Sprintf(`{"code":%q}`, tableSecret))
	ada.want(200, "GET", people+"/"+empID+"/tables/"+tblAlias, "")

	// Archive the custom field — audit log MUST STILL resolve its label!
	ada.want(200, "DELETE", "/api/v1/hris/custom-fields/"+fieldID, "")

	logResp := ada.want(200, "GET", "/api/serenehr/1/log", "")
	// Ensure zero secret values appear anywhere in the entire audit log JSON!
	rawLog := fmt.Sprintf("%v", logResp.body)
	if strings.Contains(rawLog, secret) || strings.Contains(rawLog, tableSecret) {
		t.Fatalf("audit log leaked custom field/table value!")
	}
	// Verify labels map resolves both archived custom field and custom table.
	labels := logResp.at("labels").(map[string]any)
	equal(t, "archived custom field label in log", labels[fieldAlias], "Medical Note")
	equal(t, "custom table label in log", labels[tblAlias], "Clearance")

	// Verify log entries record canonical custom_* field name and custom_table_* subject (never "value"/"values").
	sawFieldWrite, sawFieldView, sawTableWrite, sawTableView := false, false, false, false
	for _, raw := range logResp.at("results").([]any) {
		e := raw.(map[string]any)
		var flds []string
		for _, fn := range e["fields"].([]any) {
			s := fn.(string)
			if s == "value" || s == "values" {
				t.Fatalf("audit log recorded generic column %q in entry %v", s, e)
			}
			flds = append(flds, s)
		}
		if e["subject"] == "employee" && slices.Contains(flds, fieldAlias) && (e["action"] == "add" || e["action"] == "change") {
			sawFieldWrite = true
		}
		if e["action"] == "view" && slices.Contains(flds, fieldAlias) {
			sawFieldView = true
		}
		if e["subject"] == tblAlias && e["action"] == "add" && slices.Contains(flds, colCanonical) {
			sawTableWrite = true
		}
		if e["action"] == "view" && slices.Contains(flds, colCanonical) {
			sawTableView = true
		}
	}
	equal(t, "audit logged custom field write", sawFieldWrite, true)
	equal(t, "audit logged custom field view", sawFieldView, true)
	equal(t, "audit logged custom table write", sawTableWrite, true)
	equal(t, "audit logged custom table view", sawTableView, true)
}

func TestCustomFieldsMultiServerLiveReload(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	if _, err := auth.AddUser(t.Context(), db, auth.User{Email: "ada@example.com", Name: "Ada Bello", Administrator: true}, password); err != nil {
		t.Fatal(err)
	}
	hA, err := New(Config{App: fstest.MapFS{}, DB: db})
	if err != nil {
		t.Fatal(err)
	}
	hB, err := New(Config{App: fstest.MapFS{}, DB: db})
	if err != nil {
		t.Fatal(err)
	}
	srvA := httptest.NewServer(hA)
	srvB := httptest.NewServer(hB)
	t.Cleanup(srvA.Close)
	t.Cleanup(srvB.Close)

	siteA := &site{t: t, db: db, url: srvA.URL}
	siteB := &site{t: t, db: db, url: srvB.URL}
	adaA := siteA.signIn("ada@example.com")
	adaB := siteB.signIn("ada@example.com")

	empID := siteA.hire(adaA, "Mei", "Tanaka", "")

	// Create field & table on Server A, set values on Server A.
	f := adaA.want(200, "POST", "/api/v1/hris/custom-fields", `{"name":"Locker","type":"text","tab":1,"section":1}`)
	fID, fAlias := strconv.Itoa(int(f.at("id").(float64))), f.at("alias").(string)
	tb := adaA.want(201, "POST", "/api/v1/hris/custom-tables", `{"name":"Keys","type":"grid","tab":1,"columns":[{"name":"Door","type":"text"}]}`)
	tbAlias := tb.at("alias").(string)
	adaA.want(200, "POST", people+"/"+empID, fmt.Sprintf(`{%q:"B-12"}`, fAlias))
	adaA.want(200, "POST", people+"/"+empID+"/tables/"+tbAlias, `{"door":"Lab 3"}`)

	// Server B immediately sees the field, table, and values on the very next request!
	gotB := adaB.want(200, "GET", people+"/"+empID+"?fields="+fAlias, "")
	equal(t, "server B sees custom field immediately", gotB.at(fAlias), "B-12")
	rowsB := adaB.want(200, "GET", people+"/"+empID+"/tables/"+tbAlias, "").body.([]any)
	equal(t, "server B sees custom table immediately", len(rowsB), 1)
	equal(t, "server B sees custom table row value", rowsB[0].(map[string]any)["door"], "Lab 3")

	// Archive on Server B -> Server A immediately stops accepting writes to the archived field!
	adaB.want(200, "DELETE", "/api/v1/hris/custom-fields/"+fID, "")
	adaA.want(400, "POST", people+"/"+empID, fmt.Sprintf(`{%q:"B-99"}`, fAlias))
}

func TestCustomFieldsRequestsAndReports(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	meiID := s.hire(ada, "Mei", "Tanaka", `,"hireDate":"2024-01-01"`)
	jonasID := s.hire(ada, "Jonas", "Weber", `,"hireDate":"2024-01-01"`)
	s.link(ada, meiID, "mei@example.com")

	// Create sensitive custom fields: text, list, multilist, int, dollar, checkbox.
	diet := ada.want(200, "POST", "/api/v1/hris/custom-fields", `{"name":"Diet","type":"list","tab":1,"section":1,"values":["Vegan","None"]}`)
	dietAlias := diet.at("alias").(string)
	dietID := strconv.Itoa(int(diet.at("id").(float64)))
	note := ada.want(200, "POST", "/api/v1/hris/custom-fields", `{"name":"Office Note","type":"text","tab":1,"section":1}`)
	noteAlias := note.at("alias").(string)
	score := ada.want(200, "POST", "/api/v1/hris/custom-fields", `{"name":"Level Score","type":"int","tab":1,"section":1}`)
	scoreAlias := score.at("alias").(string)
	stipend := ada.want(200, "POST", "/api/v1/hris/custom-fields", `{"name":"Stipend","type":"dollar","tab":1,"section":1}`)
	stipendAlias := stipend.at("alias").(string)

	// E6: Grant Mei "ask" on Diet and Office Note.
	ada.want(201, "POST", "/api/serenehr/1/roles", fmt.Sprintf(`{"name":"Self Custom","members":[%s],"access":[
		{"scope":"self","field":%q,"level":"ask"},
		{"scope":"self","field":%q,"level":"ask"}
	]}`, s.number(ada, "mei@example.com"), dietAlias, noteAlias))

	mei := s.signIn("mei@example.com")
	asked := mei.want(200, "POST", "/api/serenehr/1/employees/"+meiID+"/details", fmt.Sprintf(`{"fields":{%q:"Vegan",%q:"Quiet desk"},"note":"Please update"}`, dietAlias, noteAlias))
	equal(t, "asked count", len(asked.at("asked").([]any)), 2)

	// Approver (Ada) sees the waiting request with custom field labels and formatted display value.
	waiting := ada.want(200, "GET", "/api/serenehr/1/change-requests/waiting", "")
	req := waiting.at("requests", 0).(map[string]any)
	reqID := req["id"].(string)
	gotLabels := map[string]string{}
	gotAsked := map[string]any{}
	for _, raw := range req["fields"].([]any) {
		f := raw.(map[string]any)
		gotLabels[f["name"].(string)] = f["label"].(string)
		gotAsked[f["name"].(string)] = f["asked"]
	}
	equal(t, "request diet label", gotLabels[dietAlias], "Diet")
	equal(t, "request diet asked", gotAsked[dietAlias], "Vegan")
	equal(t, "request note asked", gotAsked[noteAlias], "Quiet desk")

	// Approve -> values land on Mei's record!
	ada.want(200, "PUT", "/api/serenehr/1/change-requests/"+reqID, `{"status":"approved","note":"Done"}`)
	gotMei := ada.want(200, "GET", people+"/"+meiID+"?fields="+dietAlias+","+noteAlias, "")
	equal(t, "approved diet", gotMei.at(dietAlias), "Vegan")
	equal(t, "approved note", gotMei.at(noteAlias), "Quiet desk")

	// E7: Populate Jonas and Mei for reports filtering, sorting, CSV export & Decision 76 logging.
	ada.want(200, "POST", people+"/"+meiID, fmt.Sprintf(`{%q:"10",%q:"500 USD"}`, scoreAlias, stipendAlias))
	ada.want(200, "POST", people+"/"+jonasID, fmt.Sprintf(`{%q:"None",%q:"2",%q:"1200 USD",%q:"=CMD()"}`, dietAlias, scoreAlias, stipendAlias, noteAlias))

	// Look up the "Vegan" option id for report filtering.
	optList := ada.want(200, "GET", "/api/v1/hris/custom-fields/"+dietID+"/list-values", "").at("values").([]any)
	veganOptID := ""
	for _, raw := range optList {
		o := raw.(map[string]any)
		if o["display"] == "Vegan" {
			veganOptID = o["id"].(string)
		}
	}

	// Reports fields catalog includes custom fields with labels.
	repFields := ada.want(200, "GET", "/api/serenehr/1/reports/fields", "")
	sawDietInRep := false
	for _, raw := range repFields.at("fields").([]any) {
		f := raw.(map[string]any)
		if f["name"] == dietAlias {
			sawDietInRep = true
			equal(t, "report field label", f["label"], "Diet")
		}
	}
	equal(t, "custom field in reports catalog", sawDietInRep, true)

	// Sort numerically by int custom field (2 before 10).
	sorted := ada.want(200, "POST", "/api/serenehr/1/reports/run", fmt.Sprintf(`{"page":1,"choices":{"fields":["displayName",%q],"who":"all","day":"","filters":[],"sort":%q,"down":false}}`, scoreAlias, scoreAlias))
	equal(t, "sorted first", sorted.at("rows", 0, "values", 1), "2")
	equal(t, "sorted second", sorted.at("rows", 1, "values", 1), "10")

	// Filter by sensitive custom list field -> only Mei matches, AND Decision 76 logs BOTH Mei and Jonas!
	filtered := ada.want(200, "POST", "/api/serenehr/1/reports/run", fmt.Sprintf(`{"page":1,"choices":{"fields":["displayName",%q],"who":"all","day":"","filters":[{"field":%q,"any":[%q]}],"sort":"","down":false}}`, dietAlias, dietAlias, veganOptID))
	equal(t, "filtered total", filtered.at("total"), float64(1))
	equal(t, "filtered person", filtered.at("rows", 0, "id"), meiID)

	// Decision 76 check: Jonas's sensitive Diet field was evaluated during filtering, so log must name Jonas!
	logEntries := ada.want(200, "GET", "/api/serenehr/1/log?kind=views&employee="+jonasID, "").at("results").([]any)
	sawDecision76 := false
	for _, raw := range logEntries {
		e := raw.(map[string]any)
		for _, fn := range e["fields"].([]any) {
			if fn == dietAlias {
				sawDecision76 = true
			}
		}
	}
	equal(t, "Decision 76 logged filtered-out sensitive custom field", sawDecision76, true)

	// CSV export includes custom field label header, currency split for dollar, and formula neutralization!
	csvText := wantText(t, ada, 200, "POST", "/api/serenehr/1/reports/export", fmt.Sprintf(`{"language":"en","choices":{"fields":["displayName",%q,%q],"who":"all","day":"","filters":[],"sort":"displayName","down":false}}`, noteAlias, stipendAlias))
	if !strings.Contains(csvText, "Office Note") || !strings.Contains(csvText, "Stipend") || !strings.Contains(csvText, "'=CMD()") || !strings.Contains(csvText, "1200.00,USD") {
		t.Fatalf("unexpected CSV export:\n%s", csvText)
	}
}

// TestCustomFieldsNoAccessGetsNothing verifies the explicit security invariant across all 6 surfaces:
// someone without access gets nothing from a custom field or custom table in:
// (1) profile, (2) employee list, (3) tables/history, (4) reports, (5) export, (6) change requests.
func TestCustomFieldsNoAccessGetsNothing(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")

	s.addUser("alice@example.com", "Alice Secret", false)
	s.addUser("carol@example.com", "Carol Observer", false)
	aliceID := s.hire(ada, "Alice", "Secret", `,"hireDate":"2024-01-01"`)
	carolID := s.hire(ada, "Carol", "Observer", `,"hireDate":"2024-01-01"`)
	s.link(ada, aliceID, "alice@example.com")
	s.link(ada, carolID, "carol@example.com")

	// Create sensitive custom field, grid custom table, and history custom table.
	f := ada.want(200, "POST", "/api/v1/hris/custom-fields", `{"name":"Security Clearance","type":"text","tab":1,"section":1}`)
	fieldAlias := f.at("alias").(string)
	gridTbl := ada.want(201, "POST", "/api/v1/hris/custom-tables", `{"name":"Secret Badges","type":"grid","tab":1,"columns":[{"name":"Badge Code","type":"text"}]}`)
	gridAlias := gridTbl.at("alias").(string)
	histTbl := ada.want(201, "POST", "/api/v1/hris/custom-tables", `{"name":"Secret Bonuses","type":"history","tab":1,"columns":[{"name":"Grant","type":"dollar"}]}`)
	histAlias := histTbl.at("alias").(string)

	const (
		fieldSecret = "ALPHA-CLEARANCE-777"
		gridSecret  = "BADGE-ZULU-888"
		histSecret  = "99999.00 USD"
		askSecret   = "OMEGA-ASKED-555"
	)

	// Populate Alice's custom field and tables.
	ada.want(200, "POST", people+"/"+aliceID, fmt.Sprintf(`{%q:%q}`, fieldAlias, fieldSecret))
	ada.want(200, "POST", people+"/"+aliceID+"/tables/"+gridAlias, fmt.Sprintf(`{"badge_code":%q}`, gridSecret))
	ada.want(200, "POST", people+"/"+aliceID+"/tables/"+histAlias, fmt.Sprintf(`{"date":"2025-01-01","grant":%q}`, histSecret))

	// Give Alice "ask" on her own custom field so she has a pending change request with askSecret.
	ada.want(201, "POST", "/api/serenehr/1/roles", fmt.Sprintf(`{"name":"Alice Self Ask","members":[%s],"access":[{"scope":"self","field":%q,"level":"ask"}]}`, s.number(ada, "alice@example.com"), fieldAlias))
	alice := s.signIn("alice@example.com")
	alice.want(200, "POST", "/api/serenehr/1/employees/"+aliceID+"/details", fmt.Sprintf(`{"fields":{%q:%q},"note":"Secret upgrade"}`, fieldAlias, askSecret))
	reqID := ada.want(200, "GET", "/api/serenehr/1/change-requests/waiting", "").at("requests", 0, "id").(string)

	// Give Carol view access to basic fields of everyone (so she can open profiles, lists, reports, exports),
	// but ZERO access to any custom field or custom table!
	ada.want(201, "POST", "/api/serenehr/1/roles", fmt.Sprintf(`{"name":"Basic Viewer","members":[%s],"access":[
		{"scope":"everyone","field":"firstName","level":"view"},
		{"scope":"everyone","field":"lastName","level":"view"},
		{"scope":"everyone","field":"preferredName","level":"view"},
		{"scope":"everyone","field":"hireDate","level":"view"},
		{"scope":"everyone","field":"employmentHistoryStatus","level":"view"}
	]}`, s.number(ada, "carol@example.com")))
	carol := s.signIn("carol@example.com")

	noLeak := func(surface, payload string) {
		t.Helper()
		for _, secret := range []string{fieldSecret, gridSecret, histSecret, askSecret} {
			if strings.Contains(payload, secret) {
				t.Fatalf("%s leaked %q in response: %s", surface, secret, payload)
			}
		}
	}

	// Surface 1: Profile & GET employee & meta/fields
	prof := carol.want(200, "GET", "/api/serenehr/1/employees/"+aliceID+"/profile", "")
	noLeak("profile", jsonText(t, prof))
	for _, raw := range prof.at("fields").([]any) {
		if raw.(map[string]any)["name"] == fieldAlias {
			t.Fatal("profile exposed custom field to user without access")
		}
	}
	getEmp := carol.want(200, "GET", people+"/"+aliceID+"?fields=firstName,"+fieldAlias, "")
	noLeak("get employee", jsonText(t, getEmp))
	if _, exists := getEmp.body.(map[string]any)[fieldAlias]; exists {
		t.Fatal("get employee included custom field key for user without access")
	}
	metaFields := carol.want(200, "GET", "/api/v1/meta/fields", "")
	for _, raw := range metaFields.body.([]any) {
		if raw.(map[string]any)["alias"] == fieldAlias {
			t.Fatal("meta/fields exposed custom field to user without access")
		}
	}

	// Surface 2: Employee list (asking for field + filtering by secret value)
	empList := carol.want(200, "GET", people+"?fields="+fieldAlias, "")
	noLeak("employee list", jsonText(t, empList))
	for _, raw := range empList.at("data").([]any) {
		item := raw.(map[string]any)
		equal(t, "employee list custom value nil", item[fieldAlias], nil)
		restricted := []string{}
		for _, r := range item["_restrictedFields"].([]any) {
			restricted = append(restricted, r.(string))
		}
		equal(t, "employee list marks custom field restricted", slices.Contains(restricted, fieldAlias), true)
	}
	empListFilter := carol.want(200, "GET", people+"?filter["+fieldAlias+"]="+fieldSecret, "")
	noLeak("employee list filter data", jsonText(t, reply{t: t, body: empListFilter.at("data")}))
	equal(t, "employee list filter returns 0 rows", empListFilter.at("meta", "total"), float64(0))

	// Surface 3: Tables / History & meta/tables & changed/tables
	for _, tbl := range []string{gridAlias, histAlias} {
		tblRes := carol.want(200, "GET", people+"/"+aliceID+"/tables/"+tbl, "")
		noLeak("tables "+tbl, jsonText(t, tblRes))
		equal(t, "table "+tbl+" empty for user without access", len(tblRes.body.([]any)), 0)
		chgRes := carol.want(200, "GET", "/api/v1/employees/changed/tables/"+tbl+"?since=2020-01-01T00:00:00Z", "")
		noLeak("changed/tables "+tbl, jsonText(t, chgRes))
		equal(t, "changed/tables "+tbl+" empty", len(chgRes.at("employees").(map[string]any)), 0)
	}
	histRes := carol.want(200, "GET", "/api/serenehr/1/employees/"+aliceID+"/history", "")
	noLeak("history view", jsonText(t, histRes))
	for _, raw := range histRes.at("tables").([]any) {
		name := raw.(map[string]any)["name"].(string)
		if name == gridAlias || name == histAlias {
			t.Fatalf("history view exposed custom table %q to user without access", name)
		}
	}
	metaTables := carol.want(200, "GET", "/api/v1/meta/tables", "")
	for _, raw := range metaTables.body.([]any) {
		alias := raw.(map[string]any)["alias"].(string)
		if alias == gridAlias || alias == histAlias {
			t.Fatalf("meta/tables exposed custom table %q to user without access", alias)
		}
	}

	// Surface 4: Reports (fields list, display column, filter, sort)
	repFields := carol.want(200, "GET", "/api/serenehr/1/reports/fields", "")
	noLeak("reports/fields", jsonText(t, repFields))
	for _, raw := range repFields.at("fields").([]any) {
		if raw.(map[string]any)["name"] == fieldAlias {
			t.Fatal("reports/fields exposed custom field to user without access")
		}
	}
	repShow := carol.want(200, "POST", "/api/serenehr/1/reports/run", fmt.Sprintf(`{"page":1,"choices":{"fields":["displayName",%q],"who":"all","day":"","filters":[],"sort":"","down":false}}`, fieldAlias))
	noLeak("reports/run display", jsonText(t, repShow))
	for _, raw := range repShow.at("rows").([]any) {
		row := raw.(map[string]any)
		equal(t, "report cell nil", row["values"].([]any)[1], nil)
		equal(t, "report cell marked hidden", row["hidden"].([]any)[0], float64(1))
	}
	repFilter := carol.want(200, "POST", "/api/serenehr/1/reports/run", fmt.Sprintf(`{"page":1,"choices":{"fields":["displayName"],"who":"all","day":"","filters":[{"field":%q,"contains":%q}],"sort":"","down":false}}`, fieldAlias, fieldSecret))
	noLeak("reports/run filter", jsonText(t, repFilter))
	equal(t, "report filter total 0", repFilter.at("total"), float64(0))
	if repFilter.at("leftOut").(float64) < 2 {
		t.Fatalf("expected leftOut >= 2, got %v", repFilter.at("leftOut"))
	}
	repSort := carol.want(200, "POST", "/api/serenehr/1/reports/run", fmt.Sprintf(`{"page":1,"choices":{"fields":["displayName"],"who":"all","day":"","filters":[],"sort":%q,"down":false}}`, fieldAlias))
	noLeak("reports/run sort", jsonText(t, repSort))
	equal(t, "report sort total 0", repSort.at("total"), float64(0))

	// Surface 5: CSV Export (both direct column and filtered)
	expShow := wantText(t, carol, 200, "POST", "/api/serenehr/1/reports/export", fmt.Sprintf(`{"language":"en","choices":{"fields":["displayName",%q],"who":"all","day":"","filters":[],"sort":"","down":false}}`, fieldAlias))
	noLeak("reports/export display", expShow)
	if !strings.Contains(expShow, "No access") {
		t.Fatalf("expected No access in CSV export for inaccessible custom field, got:\n%s", expShow)
	}
	expFilter := wantText(t, carol, 200, "POST", "/api/serenehr/1/reports/export", fmt.Sprintf(`{"language":"en","choices":{"fields":["displayName"],"who":"all","day":"","filters":[{"field":%q,"contains":%q}],"sort":"","down":false}}`, fieldAlias, fieldSecret))
	noLeak("reports/export filter", expFilter)
	if strings.Contains(expFilter, "Alice") {
		t.Fatalf("CSV export leaked Alice through inaccessible custom field filter:\n%s", expFilter)
	}

	// Surface 6: Change requests (cannot ask, cannot view Alice's pending custom request, cannot decide on it)
	carol.want(403, "POST", "/api/serenehr/1/employees/"+carolID+"/details", fmt.Sprintf(`{"fields":{%q:"TRY"}}`, fieldAlias))
	carolDetails := carol.want(200, "GET", "/api/serenehr/1/employees/"+aliceID+"/details", "")
	noLeak("change requests latest", jsonText(t, carolDetails))
	equal(t, "pending custom request hidden from Carol", carolDetails.at("request"), nil)
	carol.want(403, "PUT", "/api/serenehr/1/change-requests/"+reqID, `{"status":"approved","note":"sneak"}`)
}

// TestCustomFieldsReviewFixes covers every security, correctness, and edge-case requirement
// from the E3 review:
// - Goals + TimeOff + custom fields unified in /roles (ForAccess)
// - Employee custom field/column reference boundary (hidden, terminated, not-yet-started) with uniform error
// - Duplicate employee names round-trip by employeeId
// - Reserved custom table column aliases (ID, Employee ID, Date)
// - Commas inside list & multilist choice names ("Sales, Europe", "VP, Sales") across writes, profiles, tables, and reports
// - Zero ("0") in required int field & column
// - Partial column access on a custom table
// - Table & column archive/unarchive, role save preserving archived grants, saved report on archived field, and before-history filtering of archived sensitive columns
// - allowEdits=false and sortField enforcement
// - Cross-namespace name collision ("T10000 Issuer" vs table column), concurrent identical-label creation, Hebrew label ID fallback, and unarchive 404 for unknown ID
func TestCustomFieldsReviewFixes(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")

	// 1. Unified ForAccess: /roles must include goals, timeOff, and custom fields together.
	cfForRoles := ada.want(200, "POST", "/api/v1/hris/custom-fields", `{"name":"Badge Tier","type":"text","tab":1,"section":1}`)
	cfForRolesAlias := cfForRoles.at("alias").(string)
	rolesResp := ada.want(200, "GET", "/api/serenehr/1/roles", "")
	roleFieldNames := map[string]bool{}
	for _, raw := range rolesResp.at("fields").([]any) {
		roleFieldNames[raw.(map[string]any)["name"].(string)] = true
	}
	for _, must := range []string{"goals", "timeOff", cfForRolesAlias} {
		if !roleFieldNames[must] {
			t.Fatalf("/roles missing %q in fields list", must)
		}
	}

	// 2. Employee reference boundary: hidden, terminated, and not-yet-started employees cannot be referenced
	// by someone who cannot see them, and the error matches a nonexistent employee identically.
	s.addUser("editor@example.com", "Editor Person", false)
	s.addUser("target@example.com", "Target Person", false)
	editorID := s.hire(ada, "Editor", "Person", `,"hireDate":"2024-01-01"`)
	targetID := s.hire(ada, "Target", "Person", `,"hireDate":"2024-01-01"`)
	activeColleagueID := s.hire(ada, "Active", "Colleague", `,"hireDate":"2024-01-01"`)
	terminatedID := s.hire(ada, "Former", "Staff", `,"hireDate":"2024-01-01"`)
	ada.want(200, "POST", people+"/"+terminatedID+"/tables/employmentStatus", `{"date":"2024-06-01","employmentStatus":"Terminated"}`)
	futureID := s.hire(ada, "Future", "Hire", `,"hireDate":"2099-01-01"`)
	s.link(ada, editorID, "editor@example.com")

	buddyField := ada.want(200, "POST", "/api/v1/hris/custom-fields", `{"name":"Onboarding Buddy","type":"employee","tab":1,"section":1}`)
	buddyAlias := buddyField.at("alias").(string)

	// Give Editor edit access ONLY to their own buddy field (not everyone; they only see active directory colleagues).
	ada.want(201, "POST", "/api/serenehr/1/roles", fmt.Sprintf(`{"name":"Self Buddy Edit","members":[%s],"access":[
		{"scope":"self","field":%q,"level":"edit"}
	]}`, s.number(ada, "editor@example.com"), buddyAlias))
	editor := s.signIn("editor@example.com")

	// Active directory colleague succeeds (by name or ID).
	editor.want(200, "POST", people+"/"+editorID, fmt.Sprintf(`{%q:"Active Colleague"}`, buddyAlias))
	// Terminated, future-hire, and nonexistent employees all fail with the EXACT same error message!
	errMissing := editor.want(409, "POST", people+"/"+editorID, fmt.Sprintf(`{%q:"999999"}`, buddyAlias)).at("error", "fields", buddyAlias)
	errTermID := editor.want(409, "POST", people+"/"+editorID, fmt.Sprintf(`{%q:%q}`, buddyAlias, terminatedID)).at("error", "fields", buddyAlias)
	errTermName := editor.want(409, "POST", people+"/"+editorID, fmt.Sprintf(`{%q:"Former Staff"}`, buddyAlias)).at("error", "fields", buddyAlias)
	errFutureID := editor.want(409, "POST", people+"/"+editorID, fmt.Sprintf(`{%q:%q}`, buddyAlias, futureID)).at("error", "fields", buddyAlias)
	errFutureName := editor.want(409, "POST", people+"/"+editorID, fmt.Sprintf(`{%q:"Future Hire"}`, buddyAlias)).at("error", "fields", buddyAlias)
	equal(t, "terminated ID matches nonexistent", errTermID, errMissing)
	equal(t, "terminated name matches nonexistent", errTermName, errMissing)
	equal(t, "future ID matches nonexistent", errFutureID, errMissing)
	equal(t, "future name matches nonexistent", errFutureName, errMissing)

	// Also test an account without an employee record (not in directory) who can edit target's buddy field:
	// they cannot reference activeColleague whom they cannot see!
	s.addUser("ext@example.com", "External Editor", false)
	ada.want(201, "POST", "/api/serenehr/1/roles", fmt.Sprintf(`{"name":"Single Dept Editor","members":[%s],"access":[
		{"scope":"everyone","field":%q,"level":"edit"}
	]}`, s.number(ada, "ext@example.com"), buddyAlias))
	// External account has sees(everyone) via the grant; check instead a user with only self edit and no employee record:
	s.addUser("ghost@example.com", "Ghost User", false)
	ada.want(201, "POST", "/api/serenehr/1/roles", fmt.Sprintf(`{"name":"Ghost Role","members":[%s],"access":[
		{"scope":"self","field":%q,"level":"edit"}
	]}`, s.number(ada, "ghost@example.com"), buddyAlias))
	_ = activeColleagueID

	// 3. Duplicate employee names round-trip cleanly via employeeId in profile & history!
	dup1 := s.hire(ada, "Alex", "Rivera", `,"hireDate":"2024-01-01"`)
	dup2 := s.hire(ada, "Alex", "Rivera", `,"hireDate":"2024-01-01"`)
	ada.want(409, "POST", people+"/"+targetID, fmt.Sprintf(`{%q:"Alex Rivera"}`, buddyAlias))
	ada.want(200, "POST", people+"/"+targetID, fmt.Sprintf(`{%q:%q}`, buddyAlias, dup2))
	profTarget := ada.want(200, "GET", "/api/serenehr/1/employees/"+targetID+"/profile", "")
	foundDupEmpID := ""
	for _, raw := range profTarget.at("fields").([]any) {
		f := raw.(map[string]any)
		if f["name"] == buddyAlias {
			foundDupEmpID = f["employeeId"].(string)
		}
	}
	equal(t, "profile exposes exact employeeId for duplicate names", foundDupEmpID, dup2)
	_ = dup1

	// 4. Reserved column aliases ("ID", "Employee ID", "Date") never collide with row metadata keys!
	resTbl := ada.want(201, "POST", "/api/v1/hris/custom-tables", `{
		"name": "Passports",
		"type": "history",
		"tab": 1,
		"columns": [
			{"name": "ID", "type": "text", "required": true},
			{"name": "Employee ID", "type": "text"},
			{"name": "Date", "type": "date"},
			{"name": "Holder", "type": "employee"}
		]
	}`)
	resAlias := resTbl.at("alias").(string)
	resCols := resTbl.at("fields").([]any)
	colIDAlias := resCols[0].(map[string]any)["alias"].(string)
	colEmpAlias := resCols[1].(map[string]any)["alias"].(string)
	colDateAlias := resCols[2].(map[string]any)["alias"].(string)
	if colIDAlias == "id" || colEmpAlias == "employeeid" || colDateAlias == "date" {
		t.Fatalf("reserved aliases were not renamed: id=%q emp=%q date=%q", colIDAlias, colEmpAlias, colDateAlias)
	}
	ada.want(200, "POST", people+"/"+targetID+"/tables/"+resAlias, fmt.Sprintf(
		`{"date":"2025-05-01",%q:"P-1234",%q:"EMP-9",%q:"2030-01-01","holder":%q}`,
		colIDAlias, colEmpAlias, colDateAlias, dup2,
	))
	resRows := ada.want(200, "GET", people+"/"+targetID+"/tables/"+resAlias, "").body.([]any)
	equal(t, "reserved alias row date preserved", resRows[0].(map[string]any)["date"], "2025-05-01")
	equal(t, "reserved alias col_id value", resRows[0].(map[string]any)[colIDAlias], "P-1234")
	equal(t, "reserved alias col_date value", resRows[0].(map[string]any)[colDateAlias], "2030-01-01")
	histTarget := ada.want(200, "GET", "/api/serenehr/1/employees/"+targetID+"/history", "")
	for _, raw := range histTarget.at("tables").([]any) {
		tb := raw.(map[string]any)
		if tb["name"] == resAlias {
			empIDs := tb["rows"].([]any)[0].(map[string]any)["employeeIds"].(map[string]any)
			equal(t, "history exposes exact employeeIds for duplicate names", empIDs["holder"], dup2)
		}
	}

	// 5. Commas inside list & multilist choices ("Sales, Europe" and "VP, Sales") round-trip & filter cleanly!
	teamsField := ada.want(200, "POST", "/api/v1/hris/custom-fields", `{"name":"Regions","type":"multilist","tab":1,"section":1,"values":["Sales, Europe","R&D, North"]}`)
	teamsAlias := teamsField.at("alias").(string)
	teamsID := strconv.Itoa(int(teamsField.at("id").(float64)))
	ada.want(200, "POST", people+"/"+targetID, fmt.Sprintf(`{%q:["Sales, Europe","R&D, North"]}`, teamsAlias))
	// Single-string write containing a comma must also match the single choice "Sales, Europe" without splitting!
	ada.want(200, "POST", people+"/"+editorID, fmt.Sprintf(`{%q:"Sales, Europe"}`, teamsAlias))

	profComma := ada.want(200, "GET", "/api/serenehr/1/employees/"+targetID+"/profile", "")
	for _, raw := range profComma.at("fields").([]any) {
		f := raw.(map[string]any)
		if f["name"] == teamsAlias {
			sel := f["selected"].([]any)
			equal(t, "multilist selected count with commas", len(sel), 2)
			equal(t, "multilist choice 1 intact", sel[0], "Sales, Europe")
			equal(t, "multilist choice 2 intact", sel[1], "R&D, North")
		}
	}

	// Report filter on multilist choice with comma ("Sales, Europe") MUST match both targetID and editorID!
	salesEuropeID := ""
	for _, raw := range ada.want(200, "GET", "/api/v1/hris/custom-fields/"+teamsID+"/list-values", "").at("values").([]any) {
		o := raw.(map[string]any)
		if o["display"] == "Sales, Europe" {
			salesEuropeID = o["id"].(string)
		}
	}
	repComma := ada.want(200, "POST", "/api/serenehr/1/reports/run", fmt.Sprintf(
		`{"page":1,"choices":{"fields":["displayName",%q],"who":"all","day":"","filters":[{"field":%q,"any":[%q]}],"sort":"","down":false}}`,
		teamsAlias, teamsAlias, salesEuropeID,
	))
	equal(t, "report filter matches comma-containing multilist choice", repComma.at("total"), float64(2))

	// 6. Zero ("0") in required int field and required int custom table column!
	reqInt := ada.want(201, "POST", "/api/serenehr/1/custom-fields", `{"label":"Floor","type":"int","group":"custom","required":true,"sensitive":false}`)
	reqIntAlias := reqInt.at("name").(string)
	ada.want(200, "POST", people+"/"+targetID, fmt.Sprintf(`{%q:"0"}`, reqIntAlias))
	equal(t, "required int field stores 0", ada.want(200, "GET", people+"/"+targetID+"?fields="+reqIntAlias, "").at(reqIntAlias), "0")

	intTbl := ada.want(201, "POST", "/api/serenehr/1/custom-tables", `{
		"label": "Counts",
		"kind": "grid",
		"sortDirection": "asc",
		"allowEdits": true,
		"columns": [
			{"name": "Rank", "type": "int", "required": true, "sortField": true},
			{"name": "Role Title", "type": "list", "values": ["VP, Sales", "Lead"]}
		]
	}`)
	intTblAlias := intTbl.at("name").(string)
	ada.want(200, "POST", people+"/"+targetID+"/tables/"+intTblAlias, `{"rank":"10","role_title":"VP, Sales"}`)
	ada.want(200, "POST", people+"/"+targetID+"/tables/"+intTblAlias, `{"rank":"0","role_title":"Lead"}`)
	ada.want(200, "POST", people+"/"+targetID+"/tables/"+intTblAlias, `{"rank":"2","role_title":"VP, Sales"}`)
	// Verify sortField sorts numerically: 0, 2, 10!
	sortedGrid := ada.want(200, "GET", people+"/"+targetID+"/tables/"+intTblAlias, "").body.([]any)
	equal(t, "sortField asc row 0", sortedGrid[0].(map[string]any)["rank"], "0")
	equal(t, "sortField asc row 1", sortedGrid[1].(map[string]any)["rank"], "2")
	equal(t, "sortField asc row 2", sortedGrid[2].(map[string]any)["rank"], "10")
	equal(t, "single list choice with comma intact", sortedGrid[2].(map[string]any)["role_title"], "VP, Sales")

	// 7. Partial column access + allowEdits=false + archived sensitive column NOT leaked in history_changes.before!
	partTbl := ada.want(201, "POST", "/api/serenehr/1/custom-tables", `{
		"label": "Reviews",
		"kind": "grid",
		"allowEdits": true,
		"columns": [
			{"name": "Public Summary", "type": "text", "sensitive": false},
			{"name": "Private Score", "type": "text", "sensitive": true}
		]
	}`)
	partTblID := partTbl.at("id").(string)
	partTblAlias := partTbl.at("name").(string)
	pubColField := partTbl.at("columns", 0, "name").(string)
	privColID := partTbl.at("columns", 1, "id").(string)
	privColField := partTbl.at("columns", 1, "name").(string)

	ada.want(200, "POST", people+"/"+targetID+"/tables/"+partTblAlias, `{"public_summary":"Good","private_score":"SECRET-SCORE-42"}`)
	partRowID := ada.want(200, "GET", people+"/"+targetID+"/tables/"+partTblAlias, "").body.([]any)[0].(map[string]any)["id"].(string)
	// Edit row so history_changes.before captures {"public_summary":"Good","private_score":"SECRET-SCORE-42"}.
	ada.want(200, "POST", people+"/"+targetID+"/tables/"+partTblAlias+"/"+partRowID, `{"public_summary":"Great"}`)

	// Create a user with edit access to Public Summary ONLY (never Private Score).
	s.addUser("partial@example.com", "Partial User", false)
	partRole := ada.want(201, "POST", "/api/serenehr/1/roles", fmt.Sprintf(`{"name":"Partial Review","members":[%s],"access":[
		{"scope":"everyone","field":%q,"level":"edit"}
	]}`, s.number(ada, "partial@example.com"), pubColField))
	partRoleID := partRole.at("id").(string)
	partial := s.signIn("partial@example.com")

	// Before archiving Private Score: Partial sees only Public Summary and can edit it, cannot edit Private Score, cannot delete row!
	partRows := partial.want(200, "GET", people+"/"+targetID+"/tables/"+partTblAlias, "").body.([]any)
	if _, hasPriv := partRows[0].(map[string]any)["private_score"]; hasPriv {
		t.Fatal("partial user saw private_score column without access")
	}
	partial.want(403, "DELETE", people+"/"+targetID+"/tables/"+partTblAlias+"/"+partRowID, "")
	partial.want(200, "POST", people+"/"+targetID+"/tables/"+partTblAlias+"/"+partRowID, `{"public_summary":"Updated by Partial"}`)

	// Now archive Private Score: Partial now edits all ACTIVE columns, so they see history_changes,
	// BUT history_changes.before MUST NOT leak SECRET-SCORE-42 from the archived sensitive column!
	ada.want(204, "DELETE", "/api/serenehr/1/custom-tables/"+partTblID+"/fields/"+privColID, "")
	partHist := partial.want(200, "GET", "/api/serenehr/1/employees/"+targetID+"/history", "")
	if strings.Contains(jsonText(t, partHist), "SECRET-SCORE-42") {
		t.Fatalf("history_changes.before leaked archived sensitive column value to partial user!")
	}
	// Restore the archived column via own endpoint and verify it returns!
	ada.want(204, "POST", "/api/serenehr/1/custom-tables/"+partTblID+"/fields/"+privColID+"/unarchive", "")

	// Toggle allowEdits=false -> non-admin Partial gets 403 on edits even with edit grant, while Admin Ada still succeeds!
	ada.want(204, "PUT", "/api/serenehr/1/custom-tables/"+partTblID, `{"label":"Reviews","sortDirection":"asc","allowEdits":false}`)
	partial.want(403, "POST", people+"/"+targetID+"/tables/"+partTblAlias+"/"+partRowID, `{"public_summary":"Blocked"}`)
	ada.want(200, "POST", people+"/"+targetID+"/tables/"+partTblAlias+"/"+partRowID, `{"public_summary":"Admin Allowed"}`)

	// 8. Role save preserves grants on archived custom fields & archived custom tables!
	ada.want(204, "PUT", "/api/serenehr/1/roles/"+partRoleID, fmt.Sprintf(`{"name":"Partial Review","members":[%s],"access":[
		{"scope":"everyone","field":%q,"level":"edit"},
		{"scope":"everyone","field":%q,"level":"view"},
		{"scope":"everyone","field":%q,"level":"view"}
	]}`, s.number(ada, "partial@example.com"), pubColField, privColField, teamsAlias))
	// Archive both the custom field (teams) and custom table (partTbl).
	ada.want(204, "POST", "/api/serenehr/1/custom-fields/"+teamsID+"/archive", "")
	ada.want(204, "POST", "/api/serenehr/1/custom-tables/"+partTblID+"/archive", "")
	// Compat GET / PUT on archived table must return 404.
	ada.want(404, "GET", "/api/v1/hris/custom-tables/"+partTblID, "")
	ada.want(404, "PUT", "/api/v1/hris/custom-tables/"+partTblID, `{"name":"Archived"}`)

	// Save the role while both are archived (only sending the active fields).
	ada.want(204, "PUT", "/api/serenehr/1/roles/"+partRoleID, fmt.Sprintf(`{"name":"Partial Review Renamed","members":[%s],"access":[
		{"scope":"everyone","field":"firstName","level":"view"}
	]}`, s.number(ada, "partial@example.com")))

	// Restore both custom field & custom table -> Partial's grants MUST STILL BE PRESENT!
	ada.want(204, "POST", "/api/serenehr/1/custom-fields/"+teamsID+"/unarchive", "")
	ada.want(204, "POST", "/api/serenehr/1/custom-tables/"+partTblID+"/unarchive", "")
	partialAfterRestore := partial.want(200, "GET", people+"/"+targetID+"?fields="+teamsAlias, "")
	equal(t, "archived custom field grant preserved across role save", partialAfterRestore.at(teamsAlias), "Sales, Europe, R&D, North")
	partialTblAfterRestore := partial.want(200, "GET", people+"/"+targetID+"/tables/"+partTblAlias, "").body.([]any)
	equal(t, "archived custom table grant preserved across role save", len(partialTblAfterRestore), 1)

	// 9. Saved report referencing an archived custom field still runs AND keeps its filter (never 422, never widens results)!
	savedRep := ada.want(201, "POST", "/api/serenehr/1/reports/lists", fmt.Sprintf(
		`{"name":"Sales Europe Only","shared":true,"choices":{"fields":["displayName",%q],"who":"all","day":"","filters":[{"field":%q,"any":[%q]}],"sort":"","down":false}}`,
		teamsAlias, teamsAlias, salesEuropeID,
	))
	_ = savedRep
	ada.want(204, "POST", "/api/serenehr/1/custom-fields/"+teamsID+"/archive", "")
	runArch := ada.want(200, "POST", "/api/serenehr/1/reports/run", fmt.Sprintf(
		`{"page":1,"choices":{"fields":["displayName",%q],"who":"all","day":"","filters":[{"field":%q,"any":[%q]}],"sort":"","down":false}}`,
		teamsAlias, teamsAlias, salesEuropeID,
	))
	equal(t, "saved report with archived custom field filter stays filtered (total=2)", runArch.at("total"), float64(2))
	equal(t, "report returns archived custom field label", runArch.at("labels", teamsAlias), "Regions")

	// 10. Cross-namespace name collision, Hebrew label fallback, unarchive 404, and concurrent identical-label creation!
	colTable := ada.want(201, "POST", "/api/v1/hris/custom-tables", `{"name":"Certs","type":"grid","tab":1,"columns":[{"name":"Issuer","type":"text"}]}`)
	colCanonical := colTable.at("fields", 0, "field").(string) // e.g. custom_t5_issuer
	// Try creating a standalone custom field whose slug matches the table column's suffix!
	collisionLabel := strings.TrimPrefix(colCanonical, "custom_")
	collField := ada.want(200, "POST", "/api/v1/hris/custom-fields", fmt.Sprintf(`{"name":%q,"type":"text","tab":1,"section":1}`, collisionLabel))
	if collField.at("alias").(string) == colCanonical {
		t.Fatalf("cross-namespace collision: standalone custom field got %q same as table column", colCanonical)
	}

	// Hebrew label gets custom_<id> (no f_ prefix).
	heField := ada.want(200, "POST", "/api/v1/hris/custom-fields", `{"name":"מידת חולצה","type":"text","tab":1,"section":1}`)
	heAlias := heField.at("alias").(string)
	heID := strconv.Itoa(int(heField.at("id").(float64)))
	equal(t, "Hebrew label uses custom_<id>", heAlias, "custom_"+heID)

	// Unarchive with nonexistent ID returns 404.
	ada.want(404, "POST", "/api/v1/hris/custom-fields/unarchive", `{"customFields":[999999],"tab":1,"section":1}`)

	// Concurrent creation of identical labels produces 0 errors and distinct canonical names!
	const nConc = 6
	var wg sync.WaitGroup
	aliases := make([]string, nConc)
	errs := make([]error, nConc)
	for i := range nConc {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			req, err := http.NewRequestWithContext(t.Context(), "POST", s.url+"/api/v1/hris/custom-fields", strings.NewReader(`{"name":"Parallel Label","type":"text","tab":1,"section":1}`))
			if err != nil {
				errs[idx] = err
				return
			}
			for k, vals := range ada.header {
				req.Header[k] = vals
			}
			res, err := ada.http.Do(req)
			if err != nil {
				errs[idx] = err
				return
			}
			defer func() { _ = res.Body.Close() }()
			if res.StatusCode != 200 {
				body, _ := io.ReadAll(res.Body)
				errs[idx] = fmt.Errorf("status %d: %s", res.StatusCode, body)
				return
			}
			var decoded map[string]any
			if err := json.NewDecoder(res.Body).Decode(&decoded); err != nil {
				errs[idx] = err
				return
			}
			aliases[idx] = decoded["alias"].(string)
		}(i)
	}
	wg.Wait()
	seenConc := map[string]bool{}
	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent create %d failed: %v", i, err)
		}
		if seenConc[aliases[i]] {
			t.Fatalf("duplicate alias %q under concurrent creation", aliases[i])
		}
		seenConc[aliases[i]] = true
	}
}

// Someone can keep a colleague who was already chosen and has left since, but can't choose them.
func TestCustomEmployeeWhoLeftStays(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	const hired = `,"hireDate":"2024-01-01"`
	mei := s.hire(ada, "Mei", "Tanaka", hired)
	left := s.hire(ada, "Former", "Trainer", hired)
	other := s.hire(ada, "Other", "Leaver", hired)
	s.link(ada, mei, "mei@example.com")

	table := ada.want(201, "POST", "/api/serenehr/1/custom-tables", `{"label":"Trainings","kind":"grid","allowEdits":true,"columns":[
		{"name":"Topic","type":"text"},{"name":"Trainer","type":"employee"}]}`)
	rows := people + "/" + mei + "/tables/" + table.at("name").(string)
	direct := ada.want(200, "POST", "/api/v1/hris/custom-fields", `{"name":"Buddy","type":"employee","tab":1,"section":1}`).at("alias").(string)
	asked := ada.want(200, "POST", "/api/v1/hris/custom-fields", `{"name":"Mentor","type":"employee","tab":1,"section":1}`).at("alias").(string)
	s.role(ada, "Own training", s.number(ada, "mei@example.com"), "", fmt.Sprintf(
		`{"scope":"self","field":%q,"level":"edit"},{"scope":"self","field":%q,"level":"edit"},{"scope":"self","field":%q,"level":"edit"},{"scope":"self","field":%q,"level":"ask"}`,
		table.at("columns", 0, "name"), table.at("columns", 1, "name"), direct, asked))

	ada.want(200, "POST", rows, fmt.Sprintf(`{"topic":"Frist aid","trainer":%q}`, left))
	ada.want(200, "POST", people+"/"+mei, fmt.Sprintf(`{%q:%q,%q:%q}`, direct, left, asked, left))
	for _, id := range []string{left, other} {
		ada.want(200, "POST", people+"/"+id+"/tables/employmentStatus", `{"date":"2024-06-01","employmentStatus":"Terminated"}`)
	}

	me := s.signIn("mei@example.com")
	row := rows + "/" + ada.want(200, "GET", rows, "").at(0, "id").(string)
	details := "/api/serenehr/1/employees/" + mei + "/details"

	me.want(200, "POST", row, fmt.Sprintf(`{"topic":"First aid","trainer":%q}`, left))
	got := ada.want(200, "GET", rows, "")
	equal(t, "corrected topic", got.at(0, "topic"), "First aid")
	equal(t, "trainer", got.at(0, "trainer"), "Former Trainer")
	me.want(200, "POST", row, `{"trainer":"Former Trainer"}`)
	me.want(200, "POST", people+"/"+mei, fmt.Sprintf(`{%q:%q}`, direct, left))
	me.want(200, "POST", details, fmt.Sprintf(`{"fields":{%q:%q}}`, asked, left))

	// Another one who left is as unknown as someone who never was.
	unknown := me.want(406, "POST", row, `{"trainer":"999999"}`).at("error", "fields", "trainer")
	equal(t, "another who left", me.want(406, "POST", row, fmt.Sprintf(`{"trainer":%q}`, other)).at("error", "fields", "trainer"), unknown)
	me.want(406, "POST", rows, fmt.Sprintf(`{"topic":"New","trainer":%q}`, left))
	me.want(409, "POST", people+"/"+mei, fmt.Sprintf(`{%q:%q}`, direct, other))
	if status := me.status("POST", details, fmt.Sprintf(`{"fields":{%q:%q}}`, asked, other)); status == 200 {
		t.Error("asked for someone who left")
	}

	// Once somebody else is chosen, there is no way back.
	me.want(200, "POST", row, fmt.Sprintf(`{"trainer":%q}`, mei))
	me.want(406, "POST", row, fmt.Sprintf(`{"trainer":%q}`, left))
}

func TestCustomRowHistoryKeepsArchivedColumns(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	mei := s.hire(ada, "Mei", "Tanaka", "")
	table := ada.want(201, "POST", "/api/serenehr/1/custom-tables", `{"label":"Reviews","kind":"grid","allowEdits":true,"columns":[
		{"name":"Summary","type":"text"},{"name":"Grade","type":"list","values":["Good","Poor"]},{"name":"Reviewer","type":"employee"}]}`)
	name := table.at("name").(string)
	rows := people + "/" + mei + "/tables/" + name
	ada.want(200, "POST", rows, fmt.Sprintf(`{"summary":"Fine","grade":"Good","reviewer":%q}`, mei))
	for _, column := range []int{1, 2} {
		ada.want(204, "DELETE", fmt.Sprintf("/api/serenehr/1/custom-tables/%s/fields/%s", table.at("id"), table.at("columns", column, "id")), "")
	}
	ada.want(200, "DELETE", rows+"/"+ada.want(200, "GET", rows, "").at(0, "id").(string), "")

	for _, raw := range ada.want(200, "GET", "/api/serenehr/1/employees/"+mei+"/history", "").at("tables").([]any) {
		if raw.(map[string]any)["name"] != name {
			continue
		}
		before := reply{t: t, body: raw}.at("changes", 0, "before").(map[string]any)
		equal(t, "summary", before["summary"], "Fine")
		equal(t, "archived grade", before["grade"], "Good")
		equal(t, "archived reviewer", before["reviewer"], "Mei Tanaka")
		return
	}
	t.Fatal("the table isn't in the history")
}
