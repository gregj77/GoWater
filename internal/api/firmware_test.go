package api

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gregj77/GoWater/internal/firmware"
)

// apiImage builds a payload that passes the ESP32 app-image magic check.
func apiImage(size int) []byte {
	data := make([]byte, size)
	if size > 0 {
		data[0] = 0xE9
	}
	for index := 1; index < size; index++ {
		data[index] = byte(index)
	}
	return data
}

func firmwareRouter(store FirmwareStore) http.Handler {
	return NewRouter(&fakeTank{}, &fakeWriter{}, testIntervals(), time.Now(), WithFirmware(store))
}

func uploadRequest(t *testing.T, version, notes string, payload []byte) *http.Request {
	t.Helper()

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	if version != "" {
		_ = writer.WriteField("version", version)
	}
	if notes != "" {
		_ = writer.WriteField("notes", notes)
	}
	if payload != nil {
		part, err := writer.CreateFormFile("file", "firmware.bin")
		if err != nil {
			t.Fatalf("CreateFormFile: %v", err)
		}
		if _, err := part.Write(payload); err != nil {
			t.Fatalf("write payload: %v", err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}

	request := httptest.NewRequest(http.MethodPost, "/api/v1/firmware", body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	return request
}

func TestRouterFirmwareUploadListDelete(t *testing.T) {
	store := firmware.NewStore(t.TempDir())
	router := firmwareRouter(store)

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/firmware", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("empty list status = %d, want 200", recorder.Code)
	}
	if body := recorder.Body.String(); !strings.Contains(body, `"images":[]`) {
		t.Errorf("body = %s, want an empty images array", body)
	}

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, uploadRequest(t, "1.2.3", "first", apiImage(256)))
	if recorder.Code != http.StatusCreated {
		t.Fatalf("upload status = %d, want 201 (body %s)", recorder.Code, recorder.Body)
	}
	var image firmware.Image
	if err := json.Unmarshal(recorder.Body.Bytes(), &image); err != nil {
		t.Fatalf("decode image: %v", err)
	}
	if image.Version != "1.2.3" || image.Size != 256 || image.SHA256 == "" {
		t.Errorf("image = %+v", image)
	}

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/firmware", nil))
	var list firmwareResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(list.Images) != 1 || list.Latest != "1.2.3" {
		t.Errorf("list = %+v", list)
	}

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodDelete, "/api/v1/firmware/1.2.3", nil))
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204", recorder.Code)
	}
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodDelete, "/api/v1/firmware/1.2.3", nil))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("second delete status = %d, want 404", recorder.Code)
	}
}

func TestRouterFirmwareUploadValidates(t *testing.T) {
	router := firmwareRouter(firmware.NewStore(t.TempDir()))

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, uploadRequest(t, "", "", nil))
	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422 (body %s)", recorder.Code, recorder.Body)
	}
	var problem Problem
	if err := json.Unmarshal(recorder.Body.Bytes(), &problem); err != nil {
		t.Fatalf("decode problem: %v", err)
	}
	fields := map[string]bool{}
	for _, field := range problem.Errors {
		fields[field.Field] = true
	}
	if !fields["version"] || !fields["file"] {
		t.Errorf("fields = %+v, want version and file", problem.Errors)
	}

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, uploadRequest(t, "1.0.0", "", []byte("not an image")))
	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("non-image status = %d, want 422 (body %s)", recorder.Code, recorder.Body)
	}
}

func TestRouterFirmwareInstalledVsAvailable(t *testing.T) {
	dir := t.TempDir()
	store := firmware.NewStore(dir)
	if _, err := store.Save("1.2.3", "", bytes.NewReader(apiImage(64))); err != nil {
		t.Fatalf("seed: %v", err)
	}
	router := firmwareRouter(store)

	// Before the controller reports in, "installed" is unknown.
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/firmware", nil))
	var before firmwareResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &before); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if before.Device != nil || before.UpdateAvailable {
		t.Errorf("before report: device=%+v updateAvailable=%v, want nil/false", before.Device, before.UpdateAvailable)
	}

	// An older reported version means an update is available.
	if err := store.SaveDeviceState(firmware.DeviceState{Version: "1.0.0", ReportedAt: time.Now().UTC()}); err != nil {
		t.Fatalf("SaveDeviceState: %v", err)
	}
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/firmware", nil))
	var after firmwareResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &after); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if after.Device == nil || after.Device.Version != "1.0.0" {
		t.Fatalf("device = %+v, want 1.0.0", after.Device)
	}
	if !after.UpdateAvailable {
		t.Error("updateAvailable = false, want true (1.0.0 < 1.2.3)")
	}

	// Reporting the published version clears the flag.
	if err := store.SaveDeviceState(firmware.DeviceState{Version: "1.2.3", ReportedAt: time.Now().UTC()}); err != nil {
		t.Fatalf("SaveDeviceState: %v", err)
	}
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/firmware", nil))
	var upToDate firmwareResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &upToDate); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if upToDate.UpdateAvailable {
		t.Error("updateAvailable = true, want false (the device runs the latest)")
	}
}

func TestRouterFirmwareDownload(t *testing.T) {
	store := firmware.NewStore(t.TempDir())
	payload := apiImage(300)
	if _, err := store.Save("1.2.3", "", bytes.NewReader(payload)); err != nil {
		t.Fatalf("seed: %v", err)
	}
	router := firmwareRouter(store)

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/firmware/1.2.3/bin", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if !bytes.Equal(recorder.Body.Bytes(), payload) {
		t.Errorf("payload mismatch: got %d bytes", recorder.Body.Len())
	}
	if got := recorder.Header().Get("Content-Disposition"); !strings.Contains(got, "1.2.3.bin") {
		t.Errorf("Content-Disposition = %q, want an attachment named 1.2.3.bin", got)
	}

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/firmware/9.9.9/bin", nil))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("missing status = %d, want 404", recorder.Code)
	}
}

func TestRouterFirmwareUnavailableWithoutStore(t *testing.T) {
	recorder := httptest.NewRecorder()
	NewRouter(&fakeTank{}, &fakeWriter{}, testIntervals(), time.Now()).
		ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/firmware", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", recorder.Code)
	}
}
