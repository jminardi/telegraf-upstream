package modbus

import (
	"maps"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/influxdata/telegraf/metric"
	"github.com/influxdata/telegraf/testutil"
)

// groupWithSeriesGrouper groups the fields of the requests with a
// metric.SeriesGrouper. It is the reference the series cache is compared with.
func groupWithSeriesGrouper(grouper *metric.SeriesGrouper, timestamp time.Time, tags map[string]string, requests []request) {
	for i := range requests {
		for j := range requests[i].fields {
			f := &requests[i].fields[j]
			ftags := make(map[string]string, len(tags)+len(f.tags))
			maps.Copy(ftags, tags)
			maps.Copy(ftags, f.tags)
			measurement := "modbus"
			if f.measurement != "" {
				measurement = f.measurement
			}
			grouper.Add(measurement, ftags, timestamp, f.name, f.value)
		}
	}
}

// The series cache must group fields the same way metric.SeriesGrouper does,
// on the first poll and on every later one.
func TestSeriesCacheMatchesSeriesGrouper(t *testing.T) {
	cellTags := map[string]string{"level": "cell", "cell": "1"}
	moduleTags := map[string]string{"level": "mod"}
	// Differs from moduleTags only by a key the plugin tags also set, so the
	// merged tag sets of the two are equal and their fields share a series.
	overrideTags := map[string]string{"level": "mod", "slave_id": "1"}

	requests := []request{
		{fields: []field{
			{name: "v", measurement: "modbus", tags: cellTags},
			{name: "t", measurement: "modbus", tags: cellTags},
			{name: "soc", tags: moduleTags},
			{name: "soh", tags: overrideTags},
			{name: "a", measurement: "other", tags: moduleTags},
		}},
		{fields: []field{
			{name: "i", tags: cellTags},
		}},
	}

	var cache seriesCache
	// The plugin-level tags change between polls to check that a series is
	// not reused for a different tag set.
	for poll, source := range []string{"a", "a", "b", "a"} {
		timestamp := time.Unix(int64(1000+poll), 0)
		for i := range requests {
			for j := range requests[i].fields {
				requests[i].fields[j].value = poll*100 + i*10 + j
			}
		}

		grouper := metric.NewSeriesGrouper()
		collector := cache.collector(timestamp)
		// The plugin reuses one tag map and changes the register type in it.
		tags := map[string]string{"name": "dev", "slave_id": "1", "source": source}
		for _, registerType := range []string{cHoldingRegisters, cInputRegisters} {
			tags["type"] = registerType
			groupWithSeriesGrouper(grouper, timestamp, tags, requests)
			collectFields(collector, tags, requests)
		}

		require.NotEmpty(t, collector.metrics)
		testutil.RequireMetricsEqual(t, grouper.Metrics(), collector.metrics)
	}
}

// benchmarkRequests returns the fields of a device with one field per metric,
// which is the layout where grouping costs the most per field.
func benchmarkRequests(fields int) []request {
	requests := make([]request, 0, fields/100)
	for i := 0; i < fields; i += 100 {
		r := request{fields: make([]field, 0, 100)}
		for j := i; j < i+100 && j < fields; j++ {
			r.fields = append(r.fields, field{
				name:  "value",
				value: uint64(j),
				tags:  map[string]string{"point": "p" + strconv.Itoa(j), "unit": "V"},
			})
		}
		requests = append(requests, r)
	}
	return requests
}

func BenchmarkCollectFieldsSeriesGrouper(b *testing.B) {
	requests := benchmarkRequests(10000)
	tags := map[string]string{"name": "dev", "slave_id": "1", "type": cHoldingRegisters}
	timestamp := time.Unix(1000, 0)

	b.ReportAllocs()
	for b.Loop() {
		grouper := metric.NewSeriesGrouper()
		groupWithSeriesGrouper(grouper, timestamp, tags, requests)
		if len(grouper.Metrics()) != 10000 {
			b.Fatal("unexpected number of metrics")
		}
	}
}

func BenchmarkCollectFieldsSeriesCache(b *testing.B) {
	requests := benchmarkRequests(10000)
	tags := map[string]string{"name": "dev", "slave_id": "1", "type": cHoldingRegisters}
	timestamp := time.Unix(1000, 0)

	var cache seriesCache
	b.ReportAllocs()
	for b.Loop() {
		collector := cache.collector(timestamp)
		collectFields(collector, tags, requests)
		if len(collector.metrics) != 10000 {
			b.Fatal("unexpected number of metrics")
		}
	}
}
