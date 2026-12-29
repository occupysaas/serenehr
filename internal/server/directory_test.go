package server

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"testing"
)

func picture(t *testing.T, w, h int) []byte {
	t.Helper()
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func inJSON(file []byte) string {
	return fmt.Sprintf(`{"fileBase64":%q}`, base64.StdEncoding.EncodeToString(file))
}

func TestDirectory(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	const directory, chosen = "/api/serenehr/1/directory", "/api/serenehr/1/directory/fields"
	ada.want(404, "GET", people+"/directory", "") // nobody is in it
	rosa := s.hire(ada, "Rosa", "Almeida", `,"workEmail":"rosa@example.com","homePhone":"555-0100","mobilePhone":"555-0101","birthDate":"1980-01-01"`)
	own := s.hire(ada, "Mei", "Tanaka", `,"preferredName":"May","reportsTo":"`+rosa+`"`)
	s.hire(ada, "Noa", "Later", `,"hireDate":"2199-01-01"`)
	s.hire(ada, "Jonas", "Gone", `,"employmentHistoryStatus":"Terminated"`)

	// Only for people who work here.
	mei.want(403, "GET", directory, "")
	mei.want(403, "GET", people+"/directory", "")
	s.anonymous().want(401, "GET", directory, "")
	s.anonymous().want(401, "GET", people+"/directory", "")
	s.link(ada, own, "mei@example.com")

	got := mei.want(200, "GET", directory, "")
	list := got.at("people").([]any)
	equal(t, "people", len(list), 2)
	equal(t, "name", got.at("people", 0, "name"), "Rosa Almeida")
	equal(t, "email", got.at("people", 0, "values", "workEmail"), "rosa@example.com")
	equal(t, "manager", got.at("people", 1, "managerId"), rosa)
	equal(t, "no profile", got.at("people", 0, "profile"), false)
	equal(t, "own profile", got.at("people", 1, "profile"), true)
	equal(t, "choices", len(got.at("choices").([]any)), 0)
	values := got.at("people", 0, "values").(map[string]any)
	for _, name := range []string{"homePhone", "mobilePhone", "birthDate", "hireDate", "status", "supervisorEid"} {
		if _, there := values[name]; there {
			t.Errorf("the directory shows %s", name)
		}
	}
	// The directory opens nothing else.
	mei.want(403, "GET", people+"/"+rosa+"?fields=workEmail", "")
	equal(t, "list", mei.want(200, "GET", people, "").at("meta", "total"), float64(1))

	compatible := mei.want(200, "GET", people+"/directory", "")
	equal(t, "compatible", compatible.at("employees", 1, "supervisor"), "Rosa Almeida")
	equal(t, "own photo", compatible.at("employees", 1, "canUploadPhoto"), float64(1))
	equal(t, "photo of another", compatible.at("employees", 0, "canUploadPhoto"), float64(0))
	if _, there := compatible.at("employees", 0).(map[string]any)["mobilePhone"]; there {
		t.Error("the compatible directory shows a phone that isn't chosen")
	}
	equal(t, "later", len(mei.want(200, "GET", people+"/directory?onlyCurrent=false", "").at("employees").([]any)), 3)

	// Choosing.
	mei.want(403, "PUT", chosen, `{"fields":["mobilePhone"]}`)
	ada.want(400, "PUT", chosen, `{"fields":["payRate"]}`)
	ada.want(204, "PUT", chosen, `{"fields":["mobilePhone","mobilePhone"]}`)
	got = mei.want(200, "GET", directory, "")
	equal(t, "chosen", got.at("people", 0, "values", "mobilePhone"), "555-0101")
	equal(t, "manager isn't chosen", got.at("people", 1, "managerId"), nil)
	equal(t, "fields", len(got.at("people", 0, "values").(map[string]any)), 1)

	// Whoever left isn't let in anymore.
	ada.want(200, "POST", people+"/"+own, `{"employmentHistoryStatus":"Terminated"}`)
	mei.want(403, "GET", directory, "")
}

func TestPhotos(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ada, mei := s.signIn("ada@example.com"), s.signIn("mei@example.com")
	own, other := s.hire(ada, "Mei", "Tanaka", ""), s.hire(ada, "Rosa", "Almeida", "")
	s.link(ada, own, "mei@example.com")
	photo := func(id string) string { return people + "/" + id + "/photo" }

	mei.want(404, "GET", photo(own)+"/small", "")
	mei.want(201, "POST", photo(own), inJSON(picture(t, 400, 400)))
	mei.want(403, "POST", photo(other), inJSON(picture(t, 400, 400)))
	mei.want(403, "DELETE", "/api/serenehr/1/employees/"+other+"/photo", "")
	ada.want(201, "POST", photo(other), inJSON(picture(t, 151, 150)))
	for _, bad := range []struct {
		status int
		body   string
	}{
		{400, inJSON(picture(t, 400, 300))}, {400, inJSON(picture(t, 100, 100))}, {415, inJSON([]byte("<svg/>"))},
		{400, `{"fileBase64":"?"}`}, {400, `{}`}, {400, inJSON(picture(t, 400, 400)[:200])}, {413, inJSON(picture(t, 10001, 10001))},
	} {
		ada.want(bad.status, "POST", photo(own), bad.body)
	}

	// raw gets the picture itself, as a browser does.
	raw := func(c *client, path, tag string) *http.Response {
		t.Helper()
		r, _ := http.NewRequestWithContext(t.Context(), "GET", s.url+path, nil)
		r.Header.Set("Accept", "image/*")
		if tag != "" {
			r.Header.Set("If-None-Match", tag)
		}
		reply, err := c.http.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = reply.Body.Close() })
		return reply
	}
	for size, side := range map[string]int{"original": 400, "large": 340, "medium": 170, "small": 150, "xs": 50, "tiny": 20} {
		reply := raw(mei, photo(own)+"/"+size, "")
		equal(t, "type", reply.Header.Get("Content-Type"), "image/jpeg")
		made, err := jpeg.DecodeConfig(reply.Body)
		if err != nil {
			t.Fatal(err)
		}
		equal(t, size, made.Width, side)
		equal(t, "again", raw(mei, photo(own)+"/"+size, reply.Header.Get("ETag")).StatusCode, 304)
	}
	mei.want(404, "GET", photo(own)+"/huge", "")
	address := mei.want(200, "GET", people+"/"+own+"?fields=photoUrl", "").at("photoUrl").(string)
	equal(t, "address", raw(mei, address, "").StatusCode, 200)
	equal(t, "in the list", mei.want(200, "GET", people, "").at("data", 0, "photoUrl"), address)

	// Others see it as long as it's in the directory.
	equal(t, "of a colleague", raw(mei, photo(other)+"/small", "").StatusCode, 200)
	ada.want(204, "PUT", "/api/serenehr/1/directory/fields", `{"fields":[]}`)
	mei.want(403, "GET", photo(other)+"/small", "")
	mei.want(403, "GET", photo("999")+"/small", "")
	s.anonymous().want(401, "GET", photo(own)+"/small", "")

	// As a form, also from a program that doesn't say that it is one.
	for _, says := range []bool{true, false} {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		part, _ := form.CreateFormFile("file", "me.png")
		_, _ = part.Write(picture(t, 200, 200))
		_ = form.Close()
		r, _ := http.NewRequestWithContext(t.Context(), "POST", s.url+photo(own), &body)
		if says {
			r.Header.Set("Content-Type", form.FormDataContentType())
		}
		reply, err := mei.http.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		answer, _ := io.ReadAll(reply.Body)
		_ = reply.Body.Close()
		equal(t, "form "+string(answer), reply.StatusCode, 201)
	}

	mei.want(204, "DELETE", "/api/serenehr/1/employees/"+own+"/photo", "")
	mei.want(404, "GET", photo(own)+"/small", "")
	equal(t, "removed", mei.want(200, "GET", people+"/"+own+"?fields=photoUrl", "").at("photoUrl"), nil)
}
