package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestAnySearchFallsBackAndParsesSnippet(t *testing.T) {
	var firstHits atomic.Int32
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		firstHits.Add(1)
		http.Error(w, `{"message":"temporary"}`, http.StatusServiceUnavailable)
	}))
	defer first.Close()
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer as-key" {
			t.Errorf("Authorization = %q", got)
		}
		fmt.Fprint(w, `{
		  "code":0,"message":"success","request_id":"req_1",
		  "data":{"results":[{
		    "title":"Official Docs",
		    "url":"https://docs.example/model",
		    "snippet":"context window 200000, max output tokens 8192"
		  }]}
		}`)
	}))
	defer second.Close()

	client := NewAnySearchClientWithEndpoints(2*time.Second, []string{first.URL, second.URL})
	results, err := client.Search(context.Background(), "as-key", "official model", 3)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 1 || results[0].Content != "context window 200000, max output tokens 8192" {
		t.Fatalf("results = %+v", results)
	}
	if firstHits.Load() != 1 {
		t.Fatalf("first endpoint hits = %d, want 1", firstHits.Load())
	}

	if _, err := client.Search(context.Background(), "as-key", "second", 3); err != nil {
		t.Fatalf("second Search: %v", err)
	}
	if firstHits.Load() != 1 {
		t.Fatalf("sticky healthy endpoint should avoid failed first endpoint, hits = %d", firstHits.Load())
	}
}

func TestAnySearchDoesNotFallbackOnRateLimit(t *testing.T) {
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"rate limited"}`, http.StatusTooManyRequests)
	}))
	defer first.Close()
	var secondHits atomic.Int32
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondHits.Add(1)
		fmt.Fprint(w, `{"code":0,"data":{"results":[]}}`)
	}))
	defer second.Close()

	client := NewAnySearchClientWithEndpoints(2*time.Second, []string{first.URL, second.URL})
	if _, err := client.Search(context.Background(), "as-key", "q", 1); err == nil {
		t.Fatal("429 应直接返回错误")
	}
	if secondHits.Load() != 0 {
		t.Fatalf("429 不应切换节点，second hits = %d", secondHits.Load())
	}
}

func TestAnySearchRejectsEnvelopeErrorCode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":-1,"message":"quota exhausted","request_id":"req_bad"}`)
	}))
	defer server.Close()

	client := NewAnySearchClientWithEndpoints(2*time.Second, []string{server.URL})
	_, err := client.Search(context.Background(), "as-key", "q", 1)
	if err == nil {
		t.Fatal("code=-1 应返回错误")
	}
}
