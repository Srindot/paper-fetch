// Package fetch downloads bytes and verifies that they really are a PDF.
package fetch

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

// UserAgent identifies the tool and carries a contact address, which is what
// Crossref and OpenAlex ask for in exchange for better rate limits.
var UserAgent = "fetchpaper/0.1 (https://github.com/srindot/paper-fetch)"

var Client = &http.Client{Timeout: 60 * time.Second}

// Get performs a GET with the headers that scholarly APIs expect.
func Get(url string, accept string) (*http.Response, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	return Client.Do(req)
}

// GetBytes fetches a URL and returns the body.
func GetBytes(url, accept string) ([]byte, error) {
	resp, err := Get(url, accept)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}

// ErrNotPDF reports that a download succeeded but returned something else,
// which in practice means a login wall, a bot check, or a landing page.
type ErrNotPDF struct {
	URL         string
	ContentType string
}

func (e *ErrNotPDF) Error() string {
	return fmt.Sprintf("%s did not return a PDF (served %s)", e.URL, e.ContentType)
}

// PDF downloads a URL to dst, failing unless the bytes really are a PDF.
//
// The check reads the file's magic number rather than trusting the declared
// content type, because publishers mislabel downloads and bot walls return a
// HTML page with a PDF content type often enough to matter.
func PDF(url, dst string) error {
	// A browser-ish Referer gets past the simplest hotlink checks.
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/pdf,*/*")
	req.Header.Set("Referer", "https://scholar.google.com/")

	resp, err := Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}

	head := make([]byte, 5)
	n, _ := io.ReadFull(resp.Body, head)
	if n < 5 || string(head[:4]) != "%PDF" {
		return &ErrNotPDF{URL: url, ContentType: resp.Header.Get("Content-Type")}
	}

	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(head[:n]); err != nil {
		return err
	}
	_, err = io.Copy(f, resp.Body)
	return err
}

// IsPDF reports whether a local file begins with the PDF magic number.
func IsPDF(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 5)
	if n, _ := io.ReadFull(f, head); n < 5 {
		return false
	}
	return string(head[:4]) == "%PDF"
}

// Hash returns the SHA-256 of a file, used as an identifier of last resort for
// documents that carry no DOI or arXiv number.
func Hash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
