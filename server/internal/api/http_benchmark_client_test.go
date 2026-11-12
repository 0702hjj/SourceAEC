// SPDX-License-Identifier: Apache-2.0
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

type benchmarkRoundTripper func(*http.Request) (*http.Response, error)

func (f benchmarkRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type benchmarkCountingBody struct{ remaining, read int64 }

func (b *benchmarkCountingBody) Read(p []byte) (int, error) {
	if b.remaining == 0 {
		return 0, io.EOF
	}
	n := int64(len(p))
	if n > b.remaining {
		n = b.remaining
	}
	clear(p[:n])
	b.remaining -= n
	b.read += n
	return int(n), nil
}
func (*benchmarkCountingBody) Close() error { return nil }

func TestBenchmarkDownloadConsumesTheWholeResponse(t *testing.T) {
	body := &benchmarkCountingBody{remaining: 12 << 20}
	client := &http.Client{Transport: benchmarkRoundTripper(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, ContentLength: 12 << 20, Body: body, Header: make(http.Header), Request: r}, nil
	})}
	status, _ := benchmarkRequest(client, "http://synthetic.invalid", "GET", "/api/v1/models/m_0000000000000001/download", nil)
	if status != 200 || body.read != 12<<20 {
		t.Fatalf("truncated successful download: status=%d read=%d", status, body.read)
	}
}
func TestBenchmarkDownloadRejectsTruncatedResponse(t *testing.T) {
	body := &benchmarkCountingBody{remaining: 9 << 20}
	client := &http.Client{Transport: benchmarkRoundTripper(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, ContentLength: 12 << 20, Body: body, Header: make(http.Header), Request: r}, nil
	})}
	status, _ := benchmarkRequest(client, "http://synthetic.invalid", "GET", "/api/v1/models/m_0000000000000001/download", nil)
	if status == 200 {
		t.Fatal("truncated Content-Length counted as a successful download")
	}
}

func TestBenchmarkControlOverflowAndInvalidPayloadAreFailures(t *testing.T) {
	client := &http.Client{Transport: benchmarkRoundTripper(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, ContentLength: 9 << 20, Body: &benchmarkCountingBody{remaining: 9 << 20}, Header: make(http.Header), Request: r}, nil
	})}
	if status, _ := benchmarkRequest(client, "http://synthetic.invalid", "GET", "/api/v1/models", nil); status != 0 {
		t.Fatal("oversized control response counted as success")
	}
	if status, _ := benchmarkRequest(client, "http://synthetic.invalid", "PUT", "/api/v1/models", make(chan int)); status != 0 {
		t.Fatal("unencodable payload counted as success")
	}
}

func TestBenchmarkPacedDownloadRejectsTruncationAndCancellation(t *testing.T) {
	client := &http.Client{Transport: benchmarkRoundTripper(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 206, ContentLength: 64 << 10, Body: &benchmarkCountingBody{remaining: 32 << 10}, Header: make(http.Header), Request: r}, nil
	})}
	if status, _ := benchmarkRequest(client, "http://synthetic.invalid", "GET", "/api/v1/models/m_0000000000000001/download", nil, true); status != 0 {
		t.Fatal("truncated paced range counted as success")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if n, err := consumeBenchmarkDownload(ctx, strings.NewReader("synthetic")); n != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled download consumed data: %d %v", n, err)
	}
}

func benchmarkRequest(client *http.Client, base, method, path string, body any, paced ...bool) (int, []byte) {
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			return benchmarkRequestError(err)
		}
	}
	request, err := http.NewRequest(method, base+path, bytes.NewReader(data))
	if err != nil {
		return benchmarkRequestError(err)
	}
	request.Header.Set("Authorization", "Bearer "+benchmarkToken)
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return benchmarkRequestError(err)
	}
	defer response.Body.Close()
	if (response.StatusCode == 200 || response.StatusCode == 206) && strings.HasSuffix(request.URL.Path, "/download") {
		var count int64
		if len(paced) > 0 && paced[0] {
			count, err = consumeBenchmarkDownload(request.Context(), response.Body)
		} else {
			count, err = io.Copy(io.Discard, response.Body)
		}
		if err == nil && response.ContentLength >= 0 && count != response.ContentLength {
			err = io.ErrUnexpectedEOF
		}
		if err != nil {
			return benchmarkRequestError(err)
		}
		return response.StatusCode, nil
	}
	output, err := io.ReadAll(io.LimitReader(response.Body, (8<<20)+1))
	if err != nil {
		return benchmarkRequestError(err)
	}
	if len(output) > 8<<20 {
		return 0, []byte("benchmark control response exceeds 8 MiB")
	}
	return response.StatusCode, output
}
func benchmarkRequestError(err error) (int, []byte) {
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return 504, []byte(err.Error())
	}
	return 0, []byte(err.Error())
}
func consumeBenchmarkDownload(ctx context.Context, source io.Reader) (int64, error) {
	buffer := make([]byte, 64<<10)
	ticker := time.NewTicker(2 * time.Millisecond)
	defer ticker.Stop()
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, err := io.ReadFull(source, buffer)
		total += int64(n)
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return total, nil
		}
		if err != nil {
			return total, err
		}
		select {
		case <-ctx.Done():
			return total, ctx.Err()
		case <-ticker.C:
		}
	}
}
