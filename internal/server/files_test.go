package server

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func uploadMultipart(t *testing.T, c *client, path, category, fileName, share string, content []byte, wantStatus int) (reply, http.Header) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if category != "" {
		_ = w.WriteField("category", category)
	}
	if fileName != "" {
		_ = w.WriteField("fileName", fileName)
	}
	if share != "" {
		_ = w.WriteField("share", share)
	}
	part, err := w.CreateFormFile("file", "upload.bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), "POST", c.site.url+path, &buf)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range c.header {
		req.Header[k] = v
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != wantStatus {
		t.Fatalf("POST %s = %d %s, want %d", path, res.StatusCode, data, wantStatus)
	}
	out := reply{t: t}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &out.body); err != nil {
			t.Fatalf("POST %s: %v in %s", path, err, data)
		}
	}
	return out, res.Header
}

func rawGet(t *testing.T, c *client, path string, wantStatus int) ([]byte, http.Header) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), "GET", c.site.url+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range c.header {
		req.Header[k] = v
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
	if res.StatusCode != wantStatus {
		t.Fatalf("GET %s = %d %s, want %d", path, res.StatusCode, data, wantStatus)
	}
	return data, res.Header
}

func categoryIDBySlug(t *testing.T, ada *client, slug string) string {
	t.Helper()
	list := ada.want(200, "GET", "/api/serenehr/1/file-categories", "").at("categories").([]any)
	for _, raw := range list {
		c := raw.(map[string]any)
		if c["slug"] == slug {
			return c["id"].(string)
		}
	}
	t.Fatalf("category %q not found in %v", slug, list)
	return ""
}

func TestFilesAccessMedicalVaultAndSharing(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	s.addUser("hr@example.com", "Rosa Diaz", false)
	s.addUser("mgr@example.com", "Omar Haddad", false)
	s.addUser("med@example.com", "Nadia Nurse", false)
	s.addUser("peer@example.com", "Jonas Weber", false)

	meiID := s.hire(ada, "Mei", "Tanaka", "")
	rosaID := s.hire(ada, "Rosa", "Diaz", "")
	omarID := s.hire(ada, "Omar", "Haddad", "")
	peerID := s.hire(ada, "Jonas", "Weber", "")
	s.link(ada, meiID, "mei@example.com")
	s.link(ada, rosaID, "hr@example.com")
	s.link(ada, omarID, "mgr@example.com")
	s.link(ada, peerID, "peer@example.com")
	// Mei reports to Omar.
	ada.want(200, "POST", people+"/"+meiID+"/tables/jobInfo", `{"date":"2020-01-01","reportsTo":"`+omarID+`"}`)

	// Put Rosa into the default HR role (everyone: * edit).
	roleList := ada.want(200, "GET", roles, "").at("roles").([]any)
	var hrRoleID string
	for _, raw := range roleList {
		r := raw.(map[string]any)
		if r["name"] == "HR" {
			hrRoleID = r["id"].(string)
		}
	}
	ada.want(204, "PUT", roles+"/"+hrRoleID, fmt.Sprintf(
		`{"name":"HR","permissions":["employees.add","lists.manage"],"members":[%s],"access":[{"scope":"everyone","field":"*","level":"edit"}]}`,
		s.number(ada, "hr@example.com"),
	))

	// Verify 7 seeded categories including separate tax & work-authorization + medical.
	onboardCat := categoryIDBySlug(t, ada, "onboarding")
	taxCat := categoryIDBySlug(t, ada, "tax")
	i9Cat := categoryIDBySlug(t, ada, "work-authorization")
	perfCat := categoryIDBySlug(t, ada, "performance")
	medCat := categoryIDBySlug(t, ada, "medical")
	if taxCat == i9Cat {
		t.Fatalf("tax and work-authorization must be distinct categories")
	}

	// Give Nadia explicit view access to medical files ONLY.
	s.role(ada, "Medical Viewer", s.number(ada, "med@example.com"), "", fmt.Sprintf(`{"scope":"everyone","field":"fileCategory:%s","level":"view"}`, medCat))

	hr := s.signIn("hr@example.com")
	mgr := s.signIn("mgr@example.com")
	mei := s.signIn("mei@example.com")
	med := s.signIn("med@example.com")
	peer := s.signIn("peer@example.com")

	// Ada uploads files into onboarding (unshared), work-authorization (shared), performance (unshared), and medical (unshared + shared).
	onboardFile, _ := uploadMultipart(t, ada, "/api/serenehr/1/employees/"+meiID+"/files", onboardCat, "Offer.pdf", "false", []byte("offer-bytes"), 201)
	i9File, _ := uploadMultipart(t, ada, "/api/serenehr/1/employees/"+meiID+"/files", i9Cat, "I9-form.pdf", "true", []byte("i9-bytes"), 201)
	perfFile, _ := uploadMultipart(t, ada, "/api/serenehr/1/employees/"+meiID+"/files", perfCat, "Complaint.pdf", "false", []byte("review-bytes"), 201)
	medPrivate, _ := uploadMultipart(t, ada, "/api/serenehr/1/employees/"+meiID+"/files", medCat, "Surgery letter.pdf", "false", []byte("private-med"), 201)
	medShared, _ := uploadMultipart(t, ada, "/api/serenehr/1/employees/"+meiID+"/files", medCat, "Accommodation plan.pdf", "true", []byte("shared-med"), 201)

	onboardID := onboardFile.at("id").(string)
	i9ID := i9File.at("id").(string)
	perfID := perfFile.at("id").(string)
	medPrivateID := medPrivate.at("id").(string)
	medSharedID := medShared.at("id").(string)

	// 1. HR has '*' edit, NOT medical: HR's list in BOTH APIs must NOT reveal medical files exist (not even by a count)!
	for _, listPath := range []string{
		"/api/v1/employees/" + meiID + "/files/view",
		"/api/serenehr/1/employees/" + meiID + "/files",
	} {
		raw, _ := rawGet(t, hr, listPath, 200)
		text := string(raw)
		if strings.Contains(text, "Medical &") || strings.Contains(text, `"slug":"medical"`) || strings.Contains(text, "Surgery") || strings.Contains(text, "Accommodation") || strings.Contains(text, `"isMedical":true`) {
			t.Fatalf("HR list %s leaked medical info: %s", listPath, text)
		}
		var parsed map[string]any
		_ = json.Unmarshal(raw, &parsed)
		for _, rawCat := range parsed["categories"].([]any) {
			c := rawCat.(map[string]any)
			if fmt.Sprint(c["id"]) == medCat {
				t.Fatalf("HR list %s included medical category id %s", listPath, medCat)
			}
		}
	}
	// HR category list also hides medical category.
	hrCatsRaw, _ := rawGet(t, hr, "/api/serenehr/1/file-categories", 200)
	if strings.Contains(string(hrCatsRaw), "Medical &") || strings.Contains(string(hrCatsRaw), `"slug":"medical"`) || strings.Contains(string(hrCatsRaw), `"isMedical":true`) {
		t.Fatalf("HR file-categories leaked medical category: %s", hrCatsRaw)
	}
	// HR cannot download, upload to, update, move into, or delete medical files (indistinguishable 404/400 — no existence oracle!).
	rawGet(t, hr, "/api/v1/employees/"+meiID+"/files/"+medPrivateID, 404)
	uploadMultipart(t, hr, "/api/serenehr/1/employees/"+meiID+"/files", medCat, "nope.pdf", "false", []byte("x"), 400)
	hr.want(400, "PATCH", "/api/serenehr/1/employees/"+meiID+"/files/"+onboardID, fmt.Sprintf(`{"categoryId":%s}`, medCat))
	hr.want(404, "PATCH", "/api/serenehr/1/employees/"+meiID+"/files/"+medPrivateID, `{"name":"x.pdf"}`)
	hr.want(404, "DELETE", "/api/serenehr/1/employees/"+meiID+"/files/"+medPrivateID, "")

	// Non-admin with files.manage gets 404 (not 403) when probing a medical category ID on PUT /file-categories/{id}.
	s.addUser("catmgr@example.com", "Cat Manager", false)
	catMgrID := s.hire(ada, "Cat", "Manager", "")
	s.link(ada, catMgrID, "catmgr@example.com")
	s.role(ada, "Category Manager", s.number(ada, "catmgr@example.com"), `"files.manage"`, "")
	catMgr := s.signIn("catmgr@example.com")
	catMgr.want(404, "PUT", "/api/serenehr/1/file-categories/"+medCat, `{"name":"Probed","isMedical":false,"archived":false}`)

	// Archived category still holding a file keeps canSeeFiles=true on profile!
	archCatRes := ada.want(201, "POST", "/api/serenehr/1/file-categories", `{"name":"Legacy Vault","isMedical":false}`)
	archCatID := archCatRes.at("id").(string)
	uploadMultipart(t, ada, "/api/serenehr/1/employees/"+meiID+"/files", archCatID, "Legacy.pdf", "false", []byte("legacy"), 201)
	ada.want(204, "PUT", "/api/serenehr/1/file-categories/"+archCatID, `{"name":"Legacy Vault","isMedical":false,"archived":true}`)
	s.addUser("archviewer@example.com", "Arch Viewer", false)
	archViewerID := s.hire(ada, "Arch", "Viewer", "")
	s.link(ada, archViewerID, "archviewer@example.com")
	s.role(ada, "Archive Viewer", s.number(ada, "archviewer@example.com"), "", fmt.Sprintf(`{"scope":"everyone","field":"fileCategory:%s","level":"view"}`, archCatID))
	archViewer := s.signIn("archviewer@example.com")
	equal(t, "archived category with files keeps canSeeFiles=true", archViewer.want(200, "GET", "/api/serenehr/1/employees/"+meiID+"/profile", "").at("canSeeFiles"), true)

	// 2. Explicit medical viewer CAN see and download medical files, but NOT edit or delete them.
	medData, _ := rawGet(t, med, "/api/v1/employees/"+meiID+"/files/"+medPrivateID, 200)
	equal(t, "medical viewer bytes", string(medData), "private-med")
	med.want(403, "DELETE", "/api/serenehr/1/employees/"+meiID+"/files/"+medPrivateID, "")

	// 3. Managers get NOTHING at first (including Reviews & Performance).
	// Any file the viewer cannot see answers 404 (not 403) so sequential ids reveal nothing.
	mgrList := mgr.want(200, "GET", "/api/serenehr/1/employees/"+meiID+"/files", "").at("categories").([]any)
	equal(t, "manager sees 0 categories", len(mgrList), 0)
	rawGet(t, mgr, "/api/v1/employees/"+meiID+"/files/"+perfID, 404)

	// 4. Sharing works in EVERY category (including medical and work-authorization I-9) for active self!
	meiList := mei.want(200, "GET", "/api/serenehr/1/employees/"+meiID+"/files", "").at("categories").([]any)
	equal(t, "active employee sees 2 categories with shared files", len(meiList), 2)
	gotI9, _ := rawGet(t, mei, "/api/v1/employees/"+meiID+"/files/"+i9ID, 200)
	equal(t, "active employee downloads shared I-9", string(gotI9), "i9-bytes")
	gotMedShared, _ := rawGet(t, mei, "/api/v1/employees/"+meiID+"/files/"+medSharedID, 200)
	equal(t, "active employee downloads shared medical file", string(gotMedShared), "shared-med")
	// Unshared files are invisible to the employee -> 404.
	rawGet(t, mei, "/api/v1/employees/"+meiID+"/files/"+onboardID, 404)
	rawGet(t, mei, "/api/v1/employees/"+meiID+"/files/"+medPrivateID, 404)
	// Another employee who cannot see Mei's record gets 403 from v.Find.
	rawGet(t, peer, "/api/v1/employees/"+meiID+"/files/"+i9ID, 403)

	// 5. Someone whose employment ended CANNOT open or list files that were shared with them
	// in EITHER SereneHR's own list or BambooHR's /files/view!
	ada.want(200, "POST", people+"/"+meiID+"/tables/employmentStatus", `{"date":"2020-02-01","employmentStatus":"Terminated"}`)
	termList := mei.want(200, "GET", "/api/serenehr/1/employees/"+meiID+"/files", "").at("categories").([]any)
	equal(t, "terminated employee sees 0 file categories", len(termList), 0)
	termCompatList := mei.want(200, "GET", "/api/v1/employees/"+meiID+"/files/view", "").at("categories").([]any)
	equal(t, "terminated employee sees 0 categories in BambooHR list", len(termCompatList), 0)
	rawGet(t, mei, "/api/v1/employees/"+meiID+"/files/"+i9ID, 404)
	rawGet(t, mei, "/api/v1/employees/"+meiID+"/files/"+medSharedID, 404)
	equal(t, "terminated employee profile hides Files tab", mei.want(200, "GET", "/api/serenehr/1/employees/"+meiID+"/profile", "").at("canSeeFiles"), false)
}

func TestFilesMoveCategoriesSanitizeSizeLimitAndAuditPrivacy(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	s.addUser("partial@example.com", "Sam Partial", false)

	meiID := s.hire(ada, "Mei", "Tanaka", "")
	samID := s.hire(ada, "Sam", "Partial", "")
	s.link(ada, samID, "partial@example.com")

	onboardCat := categoryIDBySlug(t, ada, "onboarding")
	generalCat := categoryIDBySlug(t, ada, "general")
	medCat := categoryIDBySlug(t, ada, "medical")

	// Sam has edit on onboarding, view-only on general.
	s.role(ada, "Partial", s.number(ada, "partial@example.com"), "", fmt.Sprintf(
		`{"scope":"everyone","field":"fileCategory:%s","level":"edit"},{"scope":"everyone","field":"fileCategory:%s","level":"view"}`,
		onboardCat, generalCat,
	))
	sam := s.signIn("partial@example.com")

	// 1. Filename cleaning (keeps upload instead of refusing): Hebrew U+200F + path traversal + bidi/control.
	hebrewUp, _ := uploadMultipart(t, sam, "/api/serenehr/1/employees/"+meiID+"/files", onboardCat, "חוזה\u200f העסקה.pdf", "false", []byte("hebrew-doc"), 201)
	equal(t, "hebrew cleaned", hebrewUp.at("name"), "חוזה העסקה.pdf")

	xssUp, _ := uploadMultipart(t, sam, "/api/serenehr/1/employees/"+meiID+"/files", onboardCat, "../../evil\u202e\x00.svg", "false", []byte("<svg onload=alert(1)>"), 201)
	equal(t, "traversal+bidi cleaned", xssUp.at("name"), "evil.svg")
	xssID := xssUp.at("id").(string)

	// Download headers neutralize HTML/SVG payloads.
	body, hdr := rawGet(t, sam, "/api/v1/employees/"+meiID+"/files/"+xssID, 200)
	equal(t, "svg bytes", string(body), "<svg onload=alert(1)>")
	equal(t, "content-type", hdr.Get("Content-Type"), "application/octet-stream")
	equal(t, "nosniff", hdr.Get("X-Content-Type-Options"), "nosniff")
	equal(t, "csp sandbox", hdr.Get("Content-Security-Policy"), "sandbox")
	if !strings.HasPrefix(hdr.Get("Content-Disposition"), "attachment;") {
		t.Fatalf("expected attachment disposition, got %q", hdr.Get("Content-Disposition"))
	}

	// 2. Moving a file requires edit access to BOTH source and destination categories.
	sam.want(403, "PATCH", "/api/serenehr/1/employees/"+meiID+"/files/"+xssID, fmt.Sprintf(`{"categoryId":%s}`, generalCat))
	// Ada has edit on both -> move succeeds.
	ada.want(204, "PATCH", "/api/serenehr/1/employees/"+meiID+"/files/"+xssID, fmt.Sprintf(`{"categoryId":%s}`, generalCat))

	// 3. is_medical cannot be turned off while category has files (409); succeeds once empty.
	medUp, _ := uploadMultipart(t, ada, "/api/serenehr/1/employees/"+meiID+"/files", medCat, "Surgery letter.pdf", "false", []byte("clinical"), 201)
	medFileID := medUp.at("id").(string)
	ada.want(409, "PUT", "/api/serenehr/1/file-categories/"+medCat, `{"name":"Medical & Accommodations","isMedical":false,"archived":false}`)

	// Download, rename, and delete the medical file to exercise every audit log path.
	rawGet(t, ada, "/api/v1/employees/"+meiID+"/files/"+medFileID, 200)
	ada.want(204, "PATCH", "/api/serenehr/1/employees/"+meiID+"/files/"+medFileID, `{"name":"Updated Surgery note.pdf"}`)
	ada.want(204, "DELETE", "/api/serenehr/1/employees/"+meiID+"/files/"+medFileID, "")

	// Now that medical category is empty, turning off is_medical works (then restore it).
	ada.want(204, "PUT", "/api/serenehr/1/file-categories/"+medCat, `{"name":"Medical & Accommodations","isMedical":false,"archived":false}`)
	ada.want(204, "PUT", "/api/serenehr/1/file-categories/"+medCat, `{"name":"Medical & Accommodations","isMedical":true,"archived":false}`)

	// 4. Category created through BambooHR API is always ordinary (is_medical = false).
	ada.want(201, "POST", "/api/v1/employees/files/categories", `["API Ordinary Folder"]`)
	var apiIsMed bool
	if err := s.db.QueryRow(t.Context(), "SELECT is_medical FROM employee_file_categories WHERE name = 'API Ordinary Folder'").Scan(&apiIsMed); err != nil {
		t.Fatal(err)
	}
	equal(t, "API category is ordinary", apiIsMed, false)

	// 5. Large upload (> 25 MiB) returns 413 Payload Too Large.
	overLimit := make([]byte, (25<<20)+1)
	uploadMultipart(t, ada, "/api/v1/employees/"+meiID+"/files", onboardCat, "huge.bin", "no", overLimit, 413)

	// 6. Audit log NEVER contains file names and has NO entries from employee_file_blobs!
	rows, err := s.db.Query(t.Context(), "SELECT subject, action, label, fields FROM log")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	wantLabel := "Medical & Accommodations #" + medFileID
	sawAdd, sawView, sawChange, sawRemove := false, false, false, false
	for rows.Next() {
		var subj, act, label string
		var flds []string
		if err := rows.Scan(&subj, &act, &label, &flds); err != nil {
			t.Fatal(err)
		}
		if subj == "employee_file_blobs" {
			t.Fatalf("employee_file_blobs must NOT have a log_change trigger")
		}
		joined := label + " " + strings.Join(flds, " ")
		for _, forbidden := range []string{"Surgery", "letter.pdf", "Updated Surgery", "חוזה", "evil.svg"} {
			if strings.Contains(joined, forbidden) {
				t.Fatalf("log entry leaked file name %q: subject=%q action=%q label=%q fields=%v", forbidden, subj, act, label, flds)
			}
		}
		if subj == "employee_files" && label == wantLabel {
			switch act {
			case "add":
				sawAdd = true
			case "view":
				sawView = true
			case "change":
				sawChange = true
			case "remove":
				sawRemove = true
			}
		}
	}
	if !sawAdd || !sawView || !sawChange || !sawRemove {
		t.Fatalf("expected add/view/change/remove log entries for %q, got add=%v view=%v change=%v remove=%v", wantLabel, sawAdd, sawView, sawChange, sawRemove)
	}

	// Verify GET /api/serenehr/1/log preserves fileCategory:<id> in fields on file download views!
	logRes := ada.want(200, "GET", "/api/serenehr/1/log?kind=views&employee="+meiID, "").at("results").([]any)
	sawAPIField := false
	for _, rawEntry := range logRes {
		e := rawEntry.(map[string]any)
		if e["subject"] == "employeeFile" && e["label"] == wantLabel {
			for _, f := range e["fields"].([]any) {
				if f == "fileCategory:"+medCat {
					sawAPIField = true
				}
			}
		}
	}
	equal(t, "GET /log preserves fileCategory:<id> on file download view", sawAPIField, true)

	// 7. BambooHR compat endpoints end-to-end (upload, list, update, download, delete).
	compatUp, locHdr := uploadMultipart(t, ada, "/api/v1/employees/"+meiID+"/files", onboardCat, "Compat.pdf", "no", []byte("compat-pdf"), 201)
	compatFileID := strconv.FormatInt(int64(compatUp.at("id").(float64)), 10)
	if !strings.HasSuffix(locHdr.Get("Location"), "/api/v1/employees/"+meiID+"/files/"+compatFileID) {
		t.Fatalf("unexpected Location header: %q", locHdr.Get("Location"))
	}
	ada.want(200, "POST", "/api/v1/employees/"+meiID+"/files/"+compatFileID, fmt.Sprintf(`{"name":"Compat Renamed.pdf","categoryId":%s,"shareWithEmployee":"yes"}`, generalCat))
	compatList := ada.want(200, "GET", "/api/v1/employees/"+meiID+"/files/view", "")
	equal(t, "compat employee id", strconv.FormatInt(int64(compatList.at("employee", "id").(float64)), 10), meiID)
	ada.want(200, "DELETE", "/api/v1/employees/"+meiID+"/files/"+compatFileID, "")
	rawGet(t, ada, "/api/v1/employees/"+meiID+"/files/"+compatFileID, 404)
}

func TestFilesPermissionsColleagueManagerUnlinkedAwayAndMove(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	s.addUser("mgr@example.com", "Omar Haddad", false)
	s.addUser("peer@example.com", "Jonas Weber", false)
	s.addUser("vispeer@example.com", "Clara Colleague", false)
	s.addUser("destonly@example.com", "Dana Dest", false)
	s.addUser("viewsrc@example.com", "Vera ViewSrc", false)
	s.addUser("nolink@example.com", "No Employee", false)
	s.addUser("nolinkhr@example.com", "No Employee HR", false)
	s.addUser("future@example.com", "Faye Future", false)

	meiID := s.hire(ada, "Mei", "Tanaka", "")
	omarID := s.hire(ada, "Omar", "Haddad", "")
	peerID := s.hire(ada, "Jonas", "Weber", "")
	visPeerID := s.hire(ada, "Clara", "Colleague", "")
	danaID := s.hire(ada, "Dana", "Dest", "")
	veraID := s.hire(ada, "Vera", "ViewSrc", "")
	// Future hire (hasn't started yet -> Viewer.Away() == true, Active() == true).
	fayeID := ada.want(201, "POST", people, `{"firstName":"Faye","lastName":"Future","hireDate":"2099-01-01"}`).at("id").(string)

	s.link(ada, meiID, "mei@example.com")
	s.link(ada, omarID, "mgr@example.com")
	s.link(ada, peerID, "peer@example.com")
	s.link(ada, visPeerID, "vispeer@example.com")
	s.link(ada, danaID, "destonly@example.com")
	s.link(ada, veraID, "viewsrc@example.com")
	s.link(ada, fayeID, "future@example.com")
	ada.want(200, "POST", people+"/"+meiID+"/tables/jobInfo", `{"date":"2020-01-01","reportsTo":"`+omarID+`"}`)

	onboardCat := categoryIDBySlug(t, ada, "onboarding")
	generalCat := categoryIDBySlug(t, ada, "general")
	perfCat := categoryIDBySlug(t, ada, "performance")
	medCat := categoryIDBySlug(t, ada, "medical")

	// Clara is a colleague who can see Mei's profile (firstName) but has NO file category access.
	s.role(ada, "Directory Viewer", s.number(ada, "vispeer@example.com"), "", `{"scope":"everyone","field":"firstName","level":"view"}`)
	// Dana: edit ONLY on destination (general), NONE on source (onboarding).
	s.role(ada, "DestOnly", s.number(ada, "destonly@example.com"), "", fmt.Sprintf(
		`{"scope":"everyone","field":"fileCategory:%s","level":"edit"}`, generalCat,
	))
	// Vera: view on source (onboarding), edit on destination (general).
	s.role(ada, "ViewSrcEditDst", s.number(ada, "viewsrc@example.com"), "", fmt.Sprintf(
		`{"scope":"everyone","field":"fileCategory:%s","level":"view"},{"scope":"everyone","field":"fileCategory:%s","level":"edit"}`,
		onboardCat, generalCat,
	))
	// Unlinked HR account + Pre-start hire both granted HR wildcard '*' edit.
	s.role(ada, "External HR", s.number(ada, "nolinkhr@example.com")+","+s.number(ada, "future@example.com"), "", `{"scope":"everyone","field":"*","level":"edit"}`)

	mei := s.signIn("mei@example.com")
	mgr := s.signIn("mgr@example.com")
	peer := s.signIn("peer@example.com")
	visPeer := s.signIn("vispeer@example.com")
	dana := s.signIn("destonly@example.com")
	vera := s.signIn("viewsrc@example.com")
	nolink := s.signIn("nolink@example.com")
	nolinkHR := s.signIn("nolinkhr@example.com")
	faye := s.signIn("future@example.com")

	// Upload files to Mei and a shared offer letter to Faye.
	onboardUp, _ := uploadMultipart(t, ada, "/api/serenehr/1/employees/"+meiID+"/files", onboardCat, "Offer.pdf", "true", []byte("offer"), 201)
	onboardID := onboardUp.at("id").(string)
	perfUp, _ := uploadMultipart(t, ada, "/api/serenehr/1/employees/"+meiID+"/files", perfCat, "Review.pdf", "false", []byte("review"), 201)
	perfID := perfUp.at("id").(string)
	medUp, _ := uploadMultipart(t, ada, "/api/serenehr/1/employees/"+meiID+"/files", medCat, "Note.pdf", "false", []byte("med"), 201)
	medID := medUp.at("id").(string)
	fayeOffer, _ := uploadMultipart(t, ada, "/api/serenehr/1/employees/"+fayeID+"/files", onboardCat, "Faye-Offer.pdf", "true", []byte("welcome-faye"), 201)
	fayeOfferID := fayeOffer.at("id").(string)

	// 1. Colleague who can see Mei (visPeer) and manager (mgr) attempting download, change, and
	//    delete on Mei's files get 404 (invisible); peer who cannot see Mei gets 403 from v.Find.
	for _, actor := range []*client{visPeer, mgr} {
		rawGet(t, actor, "/api/v1/employees/"+meiID+"/files/"+onboardID, 404)
		actor.want(404, "PATCH", "/api/serenehr/1/employees/"+meiID+"/files/"+onboardID, `{"name":"Hacked.pdf"}`)
		actor.want(404, "POST", "/api/v1/employees/"+meiID+"/files/"+onboardID, `{"name":"Hacked.pdf"}`)
		actor.want(404, "DELETE", "/api/serenehr/1/employees/"+meiID+"/files/"+onboardID, "")
		actor.want(404, "DELETE", "/api/v1/employees/"+meiID+"/files/"+onboardID, "")
		actor.want(404, "PATCH", "/api/serenehr/1/employees/"+meiID+"/files/"+perfID, `{"name":"Hacked.pdf"}`)
		actor.want(404, "DELETE", "/api/serenehr/1/employees/"+meiID+"/files/"+perfID, "")
	}
	peer.want(403, "PATCH", "/api/serenehr/1/employees/"+meiID+"/files/"+onboardID, `{"name":"Hacked.pdf"}`)
	peer.want(403, "POST", "/api/v1/employees/"+meiID+"/files/"+onboardID, `{"name":"Hacked.pdf"}`)
	peer.want(403, "DELETE", "/api/serenehr/1/employees/"+meiID+"/files/"+onboardID, "")
	peer.want(403, "DELETE", "/api/v1/employees/"+meiID+"/files/"+onboardID, "")

	// Active employee CAN see their own shared file, so change & delete return 403 (not 404).
	mei.want(403, "PATCH", "/api/serenehr/1/employees/"+meiID+"/files/"+onboardID, `{"name":"Mine.pdf"}`)
	mei.want(403, "POST", "/api/v1/employees/"+meiID+"/files/"+onboardID, `{"name":"Mine.pdf"}`)
	mei.want(403, "DELETE", "/api/serenehr/1/employees/"+meiID+"/files/"+onboardID, "")
	// Active employee trying to upload to own record is refused with 403 BEFORE reading body or taking a slot.
	mei.want(403, "POST", "/api/serenehr/1/employees/"+meiID+"/files", "")
	mei.want(403, "POST", "/api/v1/employees/"+meiID+"/files", "")

	// 2. Moving with edit access ONLY to destination category:
	//    - source none -> 404 (file invisible)
	//    - source view -> 403 (file visible, not editable)
	dana.want(404, "PATCH", "/api/serenehr/1/employees/"+meiID+"/files/"+onboardID, fmt.Sprintf(`{"categoryId":%s}`, generalCat))
	dana.want(404, "POST", "/api/v1/employees/"+meiID+"/files/"+onboardID, fmt.Sprintf(`{"categoryId":%s}`, generalCat))
	vera.want(403, "PATCH", "/api/serenehr/1/employees/"+meiID+"/files/"+onboardID, fmt.Sprintf(`{"categoryId":%s}`, generalCat))
	vera.want(403, "POST", "/api/v1/employees/"+meiID+"/files/"+onboardID, fmt.Sprintf(`{"categoryId":%s}`, generalCat))

	// 3. Account WITHOUT an employee record (v.Employee == 0):
	nolink.want(403, "GET", "/api/serenehr/1/employees/"+meiID+"/files", "")
	nolink.want(403, "GET", "/api/serenehr/1/employees/0/files", "")
	nolink.want(403, "GET", "/api/v1/employees/"+meiID+"/files/view", "")
	nolinkCats, _ := rawGet(t, nolink, "/api/serenehr/1/file-categories", 200)
	if strings.Contains(string(nolinkCats), `"isMedical":true`) {
		t.Fatalf("unlinked account saw medical category: %s", nolinkCats)
	}
	// Unlinked account WITH HR role can list/upload ordinary files, still gets 404 on medical.
	nolinkUp, _ := uploadMultipart(t, nolinkHR, "/api/serenehr/1/employees/"+meiID+"/files", generalCat, "ByUnlinkedHR.pdf", "false", []byte("hr-ok"), 201)
	rawGet(t, nolinkHR, "/api/v1/employees/"+meiID+"/files/"+nolinkUp.at("id").(string), 200)
	rawGet(t, nolinkHR, "/api/v1/employees/"+meiID+"/files/"+medID, 404)

	// 4. Pre-start employee (Viewer.Away() == true):
	//    - Even with HR role, sees NOTHING of others and cannot upload to others.
	fayeOnMei := faye.want(200, "GET", "/api/serenehr/1/employees/"+meiID+"/files", "").at("categories").([]any)
	equal(t, "pre-start hire sees 0 categories of another employee", len(fayeOnMei), 0)
	rawGet(t, faye, "/api/v1/employees/"+meiID+"/files/"+onboardID, 404)
	faye.want(403, "POST", "/api/serenehr/1/employees/"+meiID+"/files", "")
	//    - On own record: CAN list and download shared offer letter, CANNOT upload or edit/delete!
	fayeOwn := faye.want(200, "GET", "/api/serenehr/1/employees/"+fayeID+"/files", "").at("categories").([]any)
	if len(fayeOwn) == 0 {
		t.Fatalf("pre-start hire should see own shared offer letter")
	}
	gotOffer, _ := rawGet(t, faye, "/api/v1/employees/"+fayeID+"/files/"+fayeOfferID, 200)
	equal(t, "pre-start hire downloads shared offer letter", string(gotOffer), "welcome-faye")
	faye.want(403, "POST", "/api/serenehr/1/employees/"+fayeID+"/files", "")
	faye.want(403, "PATCH", "/api/serenehr/1/employees/"+fayeID+"/files/"+fayeOfferID, `{"name":"Edited.pdf"}`)
	faye.want(403, "DELETE", "/api/serenehr/1/employees/"+fayeID+"/files/"+fayeOfferID, "")

	// 5. Long Hebrew category name (40+ Hebrew letters) creates 201 cleanly (no rune split 400).
	longHebrew := strings.Repeat("מסמכים ", 12) // 84 runes, >150 bytes
	ada.want(201, "POST", "/api/serenehr/1/file-categories", fmt.Sprintf(`{"name":%q,"isMedical":false}`, longHebrew))

	// 6. Concurrent similar category names that produce the same base slug all succeed (no 500).
	similar := []string{"Race! Folder", "Race? Folder", "Race@ Folder", "Race# Folder"}
	var wg sync.WaitGroup
	errs := make(chan error, len(similar))
	for _, nm := range similar {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			req, err := http.NewRequestWithContext(t.Context(), "POST", s.url+"/api/serenehr/1/file-categories", strings.NewReader(fmt.Sprintf(`{"name":%q,"isMedical":false}`, name)))
			if err != nil {
				errs <- err
				return
			}
			for k, v := range ada.header {
				req.Header[k] = v
			}
			req.Header.Set("Content-Type", "application/json")
			res, err := ada.http.Do(req)
			if err != nil {
				errs <- err
				return
			}
			defer func() { _ = res.Body.Close() }()
			if res.StatusCode != 201 {
				b, _ := io.ReadAll(res.Body)
				errs <- fmt.Errorf("create %q = %d %s", name, res.StatusCode, b)
			}
		}(nm)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	// 7. Aborted/truncated upload breaks off inside file -> 400 (never 500).
	truncated := "--cutboundary\r\n" +
		"Content-Disposition: form-data; name=\"category\"\r\n\r\n" + onboardCat + "\r\n" +
		"--cutboundary\r\n" +
		"Content-Disposition: form-data; name=\"file\"; filename=\"cut.pdf\"\r\n\r\n" +
		"%PDF-1.4 incomplete"
	req, err := http.NewRequestWithContext(t.Context(), "POST", s.url+"/api/serenehr/1/employees/"+meiID+"/files", strings.NewReader(truncated))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range ada.header {
		req.Header[k] = v
	}
	req.Header.Set("Content-Type", "multipart/form-data; boundary=cutboundary")
	res, err := ada.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	equal(t, "aborted upload returns 400", res.StatusCode, 400)
}

func TestFilesAuditLogFiltersMedicalInSQLAndPreservesPagination(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	s.addUser("logonly@example.com", "Leo Auditor", false)
	s.addUser("deptmed@example.com", "Dora DeptMed", false)

	// Set up two departments: Workshop (Mei + Dora) and Shop (Jonas).
	ada.want(200, "PUT", "/api/v1/meta/lists/department", `{"options":[{"value":"Workshop"},{"value":"Shop"}]}`)
	meiID := s.hire(ada, "Mei", "Tanaka", "")
	jonasID := s.hire(ada, "Jonas", "Weber", "")
	leoID := s.hire(ada, "Leo", "Auditor", "")
	doraID := s.hire(ada, "Dora", "DeptMed", "")
	s.link(ada, leoID, "logonly@example.com")
	s.link(ada, doraID, "deptmed@example.com")
	ada.want(200, "POST", people+"/"+meiID+"/tables/jobInfo", `{"date":"2020-01-01","department":"Workshop"}`)
	ada.want(200, "POST", people+"/"+doraID+"/tables/jobInfo", `{"date":"2020-01-01","department":"Workshop"}`)
	ada.want(200, "POST", people+"/"+jonasID+"/tables/jobInfo", `{"date":"2020-01-01","department":"Shop"}`)

	onboardCat := categoryIDBySlug(t, ada, "onboarding")
	medCat := categoryIDBySlug(t, ada, "medical")
	medField := "fileCategory:" + medCat
	ordField := "fileCategory:" + onboardCat

	// Leo has log.view + ordinary '*' view, NO medical access.
	s.role(ada, "Log Viewer", s.number(ada, "logonly@example.com"), `"log.view"`, `{"scope":"everyone","field":"*","level":"view"}`)
	// Dora has log.view + department-scoped medical access ONLY.
	s.role(ada, "Dept Vault Auditor", s.number(ada, "deptmed@example.com"), `"log.view"`, fmt.Sprintf(
		`{"scope":"department","field":"fileCategory:%s","level":"view"}`, medCat,
	))

	leo := s.signIn("logonly@example.com")
	dora := s.signIn("deptmed@example.com")

	// Generate medical entries across EVERY action: add, view, rename, move into medical,
	// move out of medical, delete, plus a medical category rename, and a medical file on Jonas (other dept).
	ordUp, _ := uploadMultipart(t, ada, "/api/serenehr/1/employees/"+meiID+"/files", onboardCat, "Ord.pdf", "false", []byte("ord"), 201)
	ordID := ordUp.at("id").(string)
	rawGet(t, ada, "/api/v1/employees/"+meiID+"/files/"+ordID, 200)
	ada.want(204, "PATCH", "/api/serenehr/1/employees/"+meiID+"/files/"+ordID, `{"name":"Ord2.pdf"}`)
	// Move ordinary -> medical -> ordinary (both moves touch medCat!).
	ada.want(204, "PATCH", "/api/serenehr/1/employees/"+meiID+"/files/"+ordID, fmt.Sprintf(`{"categoryId":%s}`, medCat))
	ada.want(204, "PATCH", "/api/serenehr/1/employees/"+meiID+"/files/"+ordID, fmt.Sprintf(`{"categoryId":%s}`, onboardCat))
	ada.want(204, "DELETE", "/api/serenehr/1/employees/"+meiID+"/files/"+ordID, "")

	medMeiUp, _ := uploadMultipart(t, ada, "/api/serenehr/1/employees/"+meiID+"/files", medCat, "MeiMed.pdf", "false", []byte("m1"), 201)
	medMeiID := medMeiUp.at("id").(string)
	rawGet(t, ada, "/api/v1/employees/"+meiID+"/files/"+medMeiID, 200)
	ada.want(204, "PATCH", "/api/serenehr/1/employees/"+meiID+"/files/"+medMeiID, `{"name":"MeiMed2.pdf"}`)
	ada.want(204, "DELETE", "/api/serenehr/1/employees/"+meiID+"/files/"+medMeiID, "")

	medJonasUp, _ := uploadMultipart(t, ada, "/api/serenehr/1/employees/"+jonasID+"/files", medCat, "JonasMed.pdf", "false", []byte("m2"), 201)
	medJonasID := medJonasUp.at("id").(string)
	rawGet(t, ada, "/api/v1/employees/"+jonasID+"/files/"+medJonasID, 200)

	// Rename medical category and rename it back (employee_file_categories log entries).
	ada.want(204, "PUT", "/api/serenehr/1/file-categories/"+medCat, `{"name":"Medical & Accommodations (Vault)","isMedical":true,"archived":false}`)
	ada.want(204, "PUT", "/api/serenehr/1/file-categories/"+medCat, `{"name":"Medical & Accommodations","isMedical":true,"archived":false}`)

	// Seed >105 ordinary file add/remove entries interleaved with medical entries to verify SQL pagination!
	for i := range 55 {
		u, _ := uploadMultipart(t, ada, "/api/serenehr/1/employees/"+meiID+"/files", onboardCat, fmt.Sprintf("Page-%d.pdf", i), "false", []byte("p"), 201)
		ada.want(204, "DELETE", "/api/serenehr/1/employees/"+meiID+"/files/"+u.at("id").(string), "")
		if i == 10 || i == 30 {
			m, _ := uploadMultipart(t, ada, "/api/serenehr/1/employees/"+meiID+"/files", medCat, fmt.Sprintf("Hidden-%d.pdf", i), "false", []byte("h"), 201)
			ada.want(204, "DELETE", "/api/serenehr/1/employees/"+meiID+"/files/"+m.at("id").(string), "")
		}
	}

	// 1. Leo (log.view, NO medical access): page 1 must be a FULL page of 100 entries (proving SQL filtering),
	//    with ZERO medical entries across ALL pages, while ordinary file entries ARE present!
	page1 := leo.want(200, "GET", "/api/serenehr/1/log", "")
	p1Results := page1.at("results").([]any)
	equal(t, "SQL filter preserves full 100-entry first page", len(p1Results), 100)
	nextLink, ok := page1.at("_links", "next").(string)
	if !ok || nextLink == "" {
		t.Fatalf("expected _links.next on >100 log entries, got %v", page1.at("_links"))
	}
	// Strip host if nextLink is full URL.
	nextPath := nextLink
	if idx := strings.Index(nextPath, "/api/"); idx >= 0 {
		nextPath = nextPath[idx:]
	}
	page2 := leo.want(200, "GET", nextPath, "")
	allLeo := append(p1Results, page2.at("results").([]any)...)
	sawOrdinaryFile := false
	for _, raw := range allLeo {
		e := raw.(map[string]any)
		label, _ := e["label"].(string)
		if strings.Contains(label, "Medical") {
			t.Fatalf("log reader without medical access saw medical entry: %v", e)
		}
		for _, f := range e["fields"].([]any) {
			if f == medField {
				t.Fatalf("log reader without medical access saw medical field %s: %v", medField, e)
			}
			if f == ordField && e["subject"] == "employeeFile" {
				sawOrdinaryFile = true
			}
		}
	}
	equal(t, "log reader without medical access still sees ordinary file entries", sawOrdinaryFile, true)

	// 2. Dora (log.view + department-scoped medical access): sees Mei's medical entries, NEVER Jonas's!
	doraMei := dora.want(200, "GET", "/api/serenehr/1/log?employee="+meiID, "").at("results").([]any)
	sawDoraMeiMed := false
	for _, raw := range doraMei {
		e := raw.(map[string]any)
		for _, f := range e["fields"].([]any) {
			if f == medField {
				sawDoraMeiMed = true
			}
		}
	}
	equal(t, "dept-scoped medical auditor sees same-department medical entries", sawDoraMeiMed, true)

	doraJonas := dora.want(200, "GET", "/api/serenehr/1/log?employee="+jonasID, "").at("results").([]any)
	for _, raw := range doraJonas {
		e := raw.(map[string]any)
		label, _ := e["label"].(string)
		if strings.Contains(label, "Medical") {
			t.Fatalf("dept-scoped medical auditor leaked out-of-department medical entry for Jonas: %v", e)
		}
		for _, f := range e["fields"].([]any) {
			if f == medField {
				t.Fatalf("dept-scoped medical auditor leaked out-of-department medical field for Jonas: %v", e)
			}
		}
	}

	// 3. Admin (Ada) sees medical entries AND both categories in fields on a move!
	adaMei := ada.want(200, "GET", "/api/serenehr/1/log?employee="+meiID, "")
	// Check both pages for the move entry (since we added 110 entries after it).
	adaEntries := adaMei.at("results").([]any)
	if nl, ok := adaMei.at("_links", "next").(string); ok && nl != "" {
		if idx := strings.Index(nl, "/api/"); idx >= 0 {
			nl = nl[idx:]
		}
		adaEntries = append(adaEntries, ada.want(200, "GET", nl, "").at("results").([]any)...)
	}
	sawMoveWithBoth := false
	for _, raw := range adaEntries {
		e := raw.(map[string]any)
		if e["subject"] == "employeeFile" && e["action"] == "change" {
			hasMed, hasOrd := false, false
			for _, f := range e["fields"].([]any) {
				if f == medField {
					hasMed = true
				}
				if f == ordField {
					hasOrd = true
				}
			}
			if hasMed && hasOrd {
				sawMoveWithBoth = true
			}
		}
	}
	equal(t, "move entry records BOTH old and new fileCategory:<id> fields", sawMoveWithBoth, true)
}

// openFile starts a download and leaves the file on its way, as someone with a slow connection does.
func openFile(t *testing.T, c *client, path string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), "GET", c.site.url+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range c.header {
		req.Header[k] = v
	}
	res, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	equal(t, "status of a download that has started", res.StatusCode, 200)
	return res
}

// Slow downloads must not keep anyone from other files, and a file that is deleted while it is
// on its way must not look complete.
func TestFilesSlowDownloadsBlockNobody(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	meiID := s.hire(ada, "Mei", "Tanaka", "")
	onboardCat := categoryIDBySlug(t, ada, "onboarding")
	files := "/api/serenehr/1/employees/" + meiID + "/files"
	download := "/api/v1/employees/" + meiID + "/files/"

	// No multiple of a piece, and each place has its own bytes, so that a wrong order shows.
	content := make([]byte, 25<<20-12345)
	for i := range len(content) / 4 {
		binary.BigEndian.PutUint32(content[i*4:], uint32(i))
	}
	large, _ := uploadMultipart(t, ada, files, onboardCat, "Large.pdf", "no", content, 201)
	largeID := large.at("id").(string)
	small, _ := uploadMultipart(t, ada, files, onboardCat, "Small.pdf", "no", []byte("small"), 201)

	var slow []*http.Response
	for range 6 {
		slow = append(slow, openFile(t, ada, download+largeID))
	}
	got, _ := rawGet(t, ada, download+small.at("id").(string), 200)
	equal(t, "small file during slow downloads", string(got), "small")
	uploadMultipart(t, ada, files, onboardCat, "Another.pdf", "no", []byte("another"), 201)

	whole, err := io.ReadAll(slow[0].Body)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "the large file arrives as it was", bytes.Equal(whole, content), true)

	ada.want(204, "DELETE", files+"/"+largeID, "")
	if part, err := io.ReadAll(slow[1].Body); err == nil {
		t.Fatalf("a file deleted on its way ended without an error after %d of %d bytes", len(part), len(content))
	}
}

// Entries from when a category was medical stay hidden after its protection is turned off.
func TestFilesLogStaysHiddenWhenProtectionEnds(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada := s.signIn("ada@example.com")
	s.addUser("hr@example.com", "Hana HR", false)
	meiID := s.hire(ada, "Mei", "Tanaka", "")
	s.link(ada, s.hire(ada, "Hana", "HR", ""), "hr@example.com")
	s.role(ada, "HR with log", s.number(ada, "hr@example.com"), `"log.view"`, `{"scope":"everyone","field":"*","level":"edit"}`)
	hana := s.signIn("hr@example.com")
	medCat := categoryIDBySlug(t, ada, "medical")
	about := func(c *client) int {
		n := 0
		for _, raw := range c.want(200, "GET", "/api/serenehr/1/log", "").at("results").([]any) {
			for _, f := range raw.(map[string]any)["fields"].([]any) {
				if f == "fileCategory:"+medCat {
					n++
				}
			}
		}
		return n
	}

	up, _ := uploadMultipart(t, ada, "/api/serenehr/1/employees/"+meiID+"/files", medCat, "Letter.pdf", "no", []byte("x"), 201)
	ada.want(204, "DELETE", "/api/serenehr/1/employees/"+meiID+"/files/"+up.at("id").(string), "")
	equal(t, "HR while it is medical", about(hana), 0)
	ada.want(204, "PUT", "/api/serenehr/1/file-categories/"+medCat, `{"name":"Old folder","isMedical":false,"archived":false}`)
	equal(t, "HR after protection ended", about(hana), 0)
	// A later change must not forget it.
	ada.want(204, "PUT", "/api/serenehr/1/file-categories/"+medCat, `{"name":"Older folder","isMedical":false,"archived":false}`)
	equal(t, "HR after another change", about(hana), 0)
	equal(t, "the administrator sees all four", about(ada), 4)
	for _, raw := range ada.want(200, "GET", "/api/serenehr/1/log", "").at("results").([]any) {
		if strings.Contains(fmt.Sprint(raw), "was_medical") {
			t.Fatalf("the log names an internal column: %v", raw)
		}
	}
}
