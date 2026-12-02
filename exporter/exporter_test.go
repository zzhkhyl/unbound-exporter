package exporter

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

// TestCollect is a basic unit test for parsing the output format
func TestCollect(t *testing.T) {
	testData, err := os.Open("testdata/metrics.txt")
	if err != nil {
		t.Fatal(err)
	}

	ch := make(chan prometheus.Metric)
	done := make(chan struct{})

	var metrics []prometheus.Metric
	go func() {
		for m := range ch {
			metrics = append(metrics, m)
		}
		done <- struct{}{}
	}()

	err = collectFromReader(compileMetrics(), testData, ch)
	if err != nil {
		t.Fatal(err)
	}

	close(ch)
	<-done

	// 112 = 109 upstream series + 3 per-thread queries_cookie_invalid series,
	// which upstream failed to match because of a typo in the metric regex.
	if len(metrics) != 112 {
		t.Fatal("expected 112 metrics, got ", len(metrics))
	}

	found := false
	for _, m := range metrics {
		if strings.Contains(m.Desc().String(), "unbound_queries_cookie_invalid_total") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("unbound_queries_cookie_invalid_total was not exported")
	}
}

func TestLabels(t *testing.T) {
	for _, metric := range unboundMetrics {
		r := regexp.MustCompile(metric.pattern)
		if r.NumSubexp() != len(metric.labels) {
			t.Errorf("Expected %d patterns in regex, got %d on %s", len(metric.labels), r.NumSubexp(), metric.name)
		}
	}
}
