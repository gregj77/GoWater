package api

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/gregj77/GoWater/internal/firmware"
)

// FirmwareStore is the persistence side of the firmware endpoints, implemented
// by firmware.Store.
type FirmwareStore interface {
	List() ([]firmware.Image, error)
	Get(version string) (firmware.Image, string, error)
	Latest() (firmware.Image, bool, error)
	Save(version, notes string, content io.Reader) (firmware.Image, error)
	Delete(version string) error
	DeviceState() (firmware.DeviceState, bool, error)
	SaveDeviceState(state firmware.DeviceState) error
}

type firmwareResponse struct {
	Images          []firmware.Image      `json:"images"`
	Latest          string                `json:"latest,omitempty"`
	Device          *firmware.DeviceState `json:"device,omitempty"`
	UpdateAvailable bool                  `json:"updateAvailable"`
}

// Firmware lists the published images (user API), newest last.
func (h *Handler) Firmware(w http.ResponseWriter, r *http.Request) {
	if !h.firmwareReady(w) {
		return
	}

	images, err := h.firmware.List()
	if err != nil {
		writeFirmwareError(w, err)
		return
	}
	if images == nil {
		images = []firmware.Image{}
	}

	response := firmwareResponse{Images: images}
	if latest, ok, err := h.firmware.Latest(); err != nil {
		writeFirmwareError(w, err)
		return
	} else if ok {
		response.Latest = latest.Version
		// "installed vs available": only meaningful once the controller reported in.
		if device, present, err := h.firmware.DeviceState(); err != nil {
			writeFirmwareError(w, err)
			return
		} else if present {
			response.Device = &device
			response.UpdateAvailable = firmware.Compare(device.Version, latest.Version) < 0
		}
	}
	writeJSON(w, http.StatusOK, response)
}

// UploadFirmware stores a new image from a multipart form with `version`,
// optional `notes` and a `file` payload.
func (h *Handler) UploadFirmware(w http.ResponseWriter, r *http.Request) {
	if !h.firmwareReady(w) {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, firmware.MaxImageBytes+(64<<10))
	if err := r.ParseMultipartForm(firmware.MaxImageBytes + (1 << 10)); err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			writeProblem(w, http.StatusRequestEntityTooLarge, "Upload too large", "The firmware image must be at most 8 MiB.")
			return
		}
		writeProblem(w, http.StatusBadRequest, "Invalid upload",
			"Expected a multipart form with 'version', optional 'notes' and a 'file'.")
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	version := strings.TrimSpace(r.FormValue("version"))
	notes := r.FormValue("notes")

	fields := make([]FieldError, 0, 2)
	if version == "" {
		fields = append(fields, FieldError{Field: "version", Message: "is required"})
	} else if !firmware.ValidVersion(version) {
		fields = append(fields, FieldError{Field: "version", Message: "must match [0-9A-Za-z][0-9A-Za-z._-]{0,63}"})
	}

	file, _, fileErr := r.FormFile("file")
	if fileErr != nil {
		fields = append(fields, FieldError{Field: "file", Message: "is required"})
	}
	if len(fields) > 0 {
		writeProblemWithErrors(w, http.StatusUnprocessableEntity, "Validation failed",
			"One or more fields are invalid.", fields)
		return
	}
	defer file.Close()

	image, err := h.firmware.Save(version, notes, file)
	if err != nil {
		writeFirmwareError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, image)
}

// servePayload streams a stored image with the fingerprint headers the device
// (and a manual download) uses to verify the transfer.
func servePayload(w http.ResponseWriter, r *http.Request, image firmware.Image, path, disposition string) {
	file, err := os.Open(path)
	if err != nil {
		slog.Error("firmware payload open failed", "error", err, "version", image.Version)
		writeProblem(w, http.StatusInternalServerError, "Firmware unavailable", "The published firmware could not be opened.")
		return
	}
	defer file.Close()

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Firmware-Version", image.Version)
	w.Header().Set("X-Firmware-SHA256", image.SHA256)
	w.Header().Set("Cache-Control", "no-store")
	if disposition != "" {
		w.Header().Set("Content-Disposition", disposition)
	}
	http.ServeContent(w, r, image.Version+".bin", image.UploadedAt, file)
}

// DownloadFirmware streams the payload for one published image (user API), so an
// operator can also flash it by hand.
func (h *Handler) DownloadFirmware(w http.ResponseWriter, r *http.Request) {
	if !h.firmwareReady(w) {
		return
	}

	version := chi.URLParam(r, "version")
	image, path, err := h.firmware.Get(version)
	if err != nil {
		writeFirmwareError(w, err)
		return
	}
	servePayload(w, r, image, path, "attachment; filename=\""+image.Version+".bin\"")
}

// DeleteFirmware removes a published image.
func (h *Handler) DeleteFirmware(w http.ResponseWriter, r *http.Request) {
	if !h.firmwareReady(w) {
		return
	}
	if err := h.firmware.Delete(chi.URLParam(r, "version")); err != nil {
		writeFirmwareError(w, err)
		return
	}
	writeNoContent(w)
}

func (h *Handler) firmwareReady(w http.ResponseWriter) bool {
	if h.firmware == nil {
		writeProblem(w, http.StatusServiceUnavailable, "Firmware unavailable", "The firmware store is not configured.")
		return false
	}
	return true
}

func writeFirmwareError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, firmware.ErrNotFound):
		writeProblem(w, http.StatusNotFound, "Firmware image not found", "No published image matches the requested version.")
	case errors.Is(err, firmware.ErrInvalidVersion):
		writeProblemWithErrors(w, http.StatusUnprocessableEntity, "Validation failed", "One or more fields are invalid.",
			[]FieldError{{Field: "version", Message: "must match [0-9A-Za-z][0-9A-Za-z._-]{0,63}"}})
	case errors.Is(err, firmware.ErrNotAnImage):
		writeProblemWithErrors(w, http.StatusUnprocessableEntity, "Validation failed",
			"The uploaded file is not an ESP32 application image.",
			[]FieldError{{Field: "file", Message: "must be an application image (starts with 0xE9)"}})
	default:
		slog.Warn("firmware store failed", "error", err)
		writeProblem(w, http.StatusInternalServerError, "Firmware store failed", "The firmware directory could not be updated.")
	}
}
