package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"go.uber.org/zap"
)

// dipperUploadURL is the Dipper endpoint that receives the image archive.
const dipperUploadURL = "https://dipper.perconatest.com/mizar/pmm"

var (
	dipperTokenRe     = regexp.MustCompile(`^dipper_[a-zA-Z0-9_-]{41}$`)
	dipperProjectIDRe = regexp.MustCompile(`^(CS|RITM|PS)\d+$`)
)

// executeDipperSync archives the images in the supplied directory and uploads
// the resulting .tar.gz to Dipper.
func executeDipperSync(cfg *LumoConfig) {

	if err := validateDipperSyncFlags(cfg); err != nil {
		zap.S().Fatalf("error: %v", err)
	}

	zap.S().Infof("Archiving images from '%s'...", cfg.SyncDir)

	archive, count, err := createImageArchive(cfg.SyncDir)
	if err != nil {
		zap.S().Fatalf("error creating archive: %v", err)
	}

	zap.S().Infof("Compressed %d image(s) (%d bytes). Uploading to Dipper...", count, len(archive))

	msg, err := uploadArchive(cfg, archive)
	if err != nil {
		zap.S().Fatalf("error uploading archive: %v", err)
	}

	zap.S().Infof("Successfully uploaded %d image(s) for project '%s' (host '%s')", count, cfg.DipperProjectID, cfg.Hostname)

	if msg != "" {
		zap.S().Infof("Dipper: %s", msg)
	}
}

// validateDipperSyncFlags ensures all required flags and the positional
// argument are present and correctly formatted.
func validateDipperSyncFlags(cfg *LumoConfig) error {

	switch {
	case cfg.DipperToken == "":
		return fmt.Errorf("-token %w", ErrFlagRequired)
	case cfg.DipperProjectID == "":
		return fmt.Errorf("-projectid %w", ErrFlagRequired)
	case cfg.Hostname == "":
		return fmt.Errorf("-hostname %w", ErrFlagRequired)
	case cfg.SyncDir == "":
		return ErrSyncDirRequired
	case !dipperProjectIDRe.MatchString(cfg.DipperProjectID):
		return fmt.Errorf("%w (got %q)", ErrInvalidDipperProjectID, cfg.DipperProjectID)
	case !dipperTokenRe.MatchString(cfg.DipperToken):
		// Deliberately avoid logging the token value itself
		return ErrInvalidDipperToken
	}

	info, err := os.Stat(cfg.SyncDir)
	if err != nil {
		return fmt.Errorf("%w: cannot access directory '%s': %w", ErrReadingDir, cfg.SyncDir, err)
	}

	if !info.IsDir() {
		return fmt.Errorf("%w: '%s'", ErrNotADirectory, cfg.SyncDir)
	}

	return nil
}

// createImageArchive compresses every image file in dir into a .tar.gz,
// returning the archive bytes and the number of files included.
func createImageArchive(dir string) ([]byte, int, error) {

	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %w", ErrReadingDir, err)
	}

	var buf bytes.Buffer

	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)

	count := 0

	for _, entry := range entries {

		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".png") {
			continue
		}

		if err := addFileToArchive(tw, dir, entry.Name()); err != nil {
			return nil, 0, err
		}

		count++
	}

	// The tar and gzip writers must be closed before the buffer is read
	if err := tw.Close(); err != nil {
		return nil, 0, fmt.Errorf("%w: %w", ErrArchive, err)
	}

	if err := gw.Close(); err != nil {
		return nil, 0, fmt.Errorf("%w: %w", ErrArchive, err)
	}

	if count == 0 {
		return nil, 0, ErrNoImages
	}

	return buf.Bytes(), count, nil
}

// addFileToArchive writes a single file into the tar writer.
func addFileToArchive(tw *tar.Writer, dir, name string) error {

	data, err := os.ReadFile(filepath.Join(dir, name)) // #nosec
	if err != nil {
		return fmt.Errorf("%w: %w", ErrReadingFile, err)
	}

	hdr := &tar.Header{
		Name:    name,
		Mode:    0o600,
		Size:    int64(len(data)),
		ModTime: time.Now(),
	}

	if err := tw.WriteHeader(hdr); err != nil {
		return fmt.Errorf("%w: %w", ErrArchive, err)
	}

	if _, err := tw.Write(data); err != nil {
		return fmt.Errorf("%w: %w", ErrArchive, err)
	}

	return nil
}

// uploadArchive POSTs the archive to Dipper as multipart/form-data along with
// the project_id and hostname fields and the X-Dipper-Auth header. It parses
// the JSON response ({"ok": bool, "msg": string}) and returns the message,
// treating ok=false as a failure.
func uploadArchive(cfg *LumoConfig, archive []byte) (string, error) {

	var body bytes.Buffer

	writer := multipart.NewWriter(&body)

	if err := writer.WriteField("project_id", cfg.DipperProjectID); err != nil {
		return "", fmt.Errorf("%w: %w", ErrArchive, err)
	}

	if err := writer.WriteField("hostname", cfg.Hostname); err != nil {
		return "", fmt.Errorf("%w: %w", ErrArchive, err)
	}

	part, err := writer.CreateFormFile("pmmData", cfg.Hostname+".tar.gz")
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrArchive, err)
	}

	if _, err := part.Write(archive); err != nil {
		return "", fmt.Errorf("%w: %w", ErrArchive, err)
	}

	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("%w: %w", ErrArchive, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, dipperUploadURL, &body)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrCreateRequest, err)
	}

	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("X-Dipper-Auth", cfg.DipperToken)

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrExecRequest, err)
	}

	defer func() { _ = resp.Body.Close() }()

	return parseUploadResponse(resp)
}

// parseUploadResponse reads and interprets the Dipper JSON response body.
func parseUploadResponse(resp *http.Response) (string, error) {

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrReadResponse, err)
	}

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("%w: HTTP %d: %s", ErrUploadFailed, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}

	var dr DipperResponse

	if err := json.Unmarshal(respBody, &dr); err != nil {
		return "", fmt.Errorf("%w: HTTP %d: %s", ErrUploadFailed, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}

	if !dr.Ok {
		return "", fmt.Errorf("%w: %s", ErrUploadFailed, dr.Msg)
	}

	return dr.Msg, nil
}
