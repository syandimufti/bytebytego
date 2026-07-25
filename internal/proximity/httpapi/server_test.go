package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bytebytego/internal/proximity/business"
	"bytebytego/internal/proximity/spatial"
)

func newTestServer() *Server {
	svc := business.NewService(business.NewMemRepository(), spatial.NewGeohashIndex())
	return NewServer(svc)
}

// do executes a request against the server and returns the recorder.
func do(t *testing.T, srv *Server, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, target, nil)
	} else {
		r = httptest.NewRequest(method, target, strings.NewReader(body))
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, r)
	return rec
}

func createBusiness(t *testing.T, srv *Server, body string) businessResponse {
	t.Helper()
	rec := do(t, srv, http.MethodPost, "/v1/businesses", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create returned %d: %s", rec.Code, rec.Body.String())
	}
	var got businessResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	return got
}

func TestCreateAndGet(t *testing.T) {
	srv := newTestServer()
	created := createBusiness(t, srv, `{"name":"Ferry Building","latitude":37.7955,"longitude":-122.3937}`)
	if created.ID == "" {
		t.Fatal("no ID assigned")
	}

	rec := do(t, srv, http.MethodGet, "/v1/businesses/"+created.ID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get returned %d", rec.Code)
	}
	var got businessResponse
	json.Unmarshal(rec.Body.Bytes(), &got)
	if got.Name != "Ferry Building" || got.Latitude != 37.7955 {
		t.Errorf("unexpected business: %+v", got)
	}
}

func TestGetNotFound(t *testing.T) {
	srv := newTestServer()
	rec := do(t, srv, http.MethodGet, "/v1/businesses/does-not-exist", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestCreateInvalidLocation(t *testing.T) {
	srv := newTestServer()
	rec := do(t, srv, http.MethodPost, "/v1/businesses", `{"name":"bad","latitude":200,"longitude":0}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad location, got %d", rec.Code)
	}
}

func TestCreateMalformedJSON(t *testing.T) {
	srv := newTestServer()
	rec := do(t, srv, http.MethodPost, "/v1/businesses", `{"name":`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for malformed JSON, got %d", rec.Code)
	}
}

func TestUpdate(t *testing.T) {
	srv := newTestServer()
	created := createBusiness(t, srv, `{"name":"Old","latitude":37.79,"longitude":-122.40}`)

	body := `{"name":"New","latitude":37.80,"longitude":-122.41}`
	rec := do(t, srv, http.MethodPut, "/v1/businesses/"+created.ID, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("update returned %d: %s", rec.Code, rec.Body.String())
	}
	var got businessResponse
	json.Unmarshal(rec.Body.Bytes(), &got)
	if got.Name != "New" || got.Latitude != 37.80 {
		t.Errorf("update not applied: %+v", got)
	}
}

func TestDelete(t *testing.T) {
	srv := newTestServer()
	created := createBusiness(t, srv, `{"name":"Temp","latitude":37.79,"longitude":-122.40}`)

	rec := do(t, srv, http.MethodDelete, "/v1/businesses/"+created.ID, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete returned %d", rec.Code)
	}
	rec = do(t, srv, http.MethodGet, "/v1/businesses/"+created.ID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 after delete, got %d", rec.Code)
	}
}

func TestSearchNearby(t *testing.T) {
	srv := newTestServer()
	createBusiness(t, srv, `{"name":"Near","latitude":37.7905,"longitude":-122.4005}`)
	createBusiness(t, srv, `{"name":"Mid","latitude":37.7955,"longitude":-122.3937}`)
	createBusiness(t, srv, `{"name":"Far-LA","latitude":34.0522,"longitude":-118.2437}`)

	rec := do(t, srv, http.MethodGet, "/v1/search/nearby?latitude=37.7900&longitude=-122.4000&radius=2000", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("search returned %d: %s", rec.Code, rec.Body.String())
	}
	var resp searchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode search: %v", err)
	}
	if resp.Total != 2 {
		t.Fatalf("expected 2 results, got %d: %+v", resp.Total, resp.Businesses)
	}
	if resp.Businesses[0].Name != "Near" {
		t.Errorf("expected nearest-first ordering, got %s first", resp.Businesses[0].Name)
	}
	if resp.Businesses[0].DistanceMeters > resp.Businesses[1].DistanceMeters {
		t.Error("distances not ascending")
	}
}

func TestSearchMissingParam(t *testing.T) {
	srv := newTestServer()
	rec := do(t, srv, http.MethodGet, "/v1/search/nearby?latitude=37.79&longitude=-122.40", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing radius, got %d", rec.Code)
	}
}

func TestSearchLimit(t *testing.T) {
	srv := newTestServer()
	createBusiness(t, srv, `{"name":"A","latitude":37.7901,"longitude":-122.4001}`)
	createBusiness(t, srv, `{"name":"B","latitude":37.7902,"longitude":-122.4002}`)
	createBusiness(t, srv, `{"name":"C","latitude":37.7903,"longitude":-122.4003}`)

	rec := do(t, srv, http.MethodGet, "/v1/search/nearby?latitude=37.79&longitude=-122.40&radius=5000&limit=2", "")
	var resp searchResponse
	json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Total != 2 {
		t.Fatalf("limit=2 returned total %d", resp.Total)
	}
}
