package modbus

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/influxdata/telegraf"
	"github.com/influxdata/telegraf/metric"
)

// seriesCache groups the fields of a poll into metrics the way
// metric.SeriesGrouper does, with one metric per measurement and tag set. It
// determines the series of each field on the first poll only. Later polls copy
// a prepared metric instead of merging, hashing and sorting the tags of every
// field again.
type seriesCache struct {
	// tables holds one table per set of plugin-level tags, keyed by those tags.
	tables map[string]*seriesTable
	// fieldCount numbers fields when they are first collected. The number is
	// stored in field.series.
	fieldCount int
	// generation increases with every collector, so a template can tell
	// whether it already holds a metric for the poll being collected.
	generation uint64
}

// seriesTable holds the series of all fields collected with one set of
// plugin-level tags.
type seriesTable struct {
	tags    map[string]string
	byField []*seriesTemplate
	byKey   map[string]*seriesTemplate
}

type seriesTemplate struct {
	// metric carries the measurement and tags of the series and no fields.
	metric     telegraf.Metric
	generation uint64
	current    telegraf.Metric
}

// seriesCollector collects the metrics of one poll of one slave.
type seriesCollector struct {
	cache     *seriesCache
	timestamp time.Time
	metrics   []telegraf.Metric
}

func (c *seriesCache) collector(timestamp time.Time) *seriesCollector {
	if c.tables == nil {
		c.tables = make(map[string]*seriesTable)
	}
	c.generation++
	return &seriesCollector{cache: c, timestamp: timestamp}
}

// table returns the series table for a set of plugin-level tags. Callers look
// it up once per register type and pass it to add for each field. The table
// keeps its own copy of the tags, so the caller may modify the map afterwards.
func (c *seriesCollector) table(tags map[string]string) *seriesTable {
	key := tagsKey(tags)
	table := c.cache.tables[key]
	if table == nil {
		table = &seriesTable{
			tags:  maps.Clone(tags),
			byKey: make(map[string]*seriesTemplate),
		}
		c.cache.tables[key] = table
	}
	return table
}

// add records the value of a field read with the plugin-level tags of table.
func (c *seriesCollector) add(table *seriesTable, f *field, value any) {
	cache := c.cache
	if f.series == 0 {
		cache.fieldCount++
		f.series = cache.fieldCount
	}
	for len(table.byField) < f.series {
		table.byField = append(table.byField, nil)
	}

	tmpl := table.byField[f.series-1]
	if tmpl == nil {
		tmpl = table.template(f)
		table.byField[f.series-1] = tmpl
	}

	if tmpl.generation != cache.generation {
		m := tmpl.metric.Copy()
		m.SetTime(c.timestamp)
		tmpl.current = m
		tmpl.generation = cache.generation
		c.metrics = append(c.metrics, m)
	}
	tmpl.current.AddField(f.name, value)
}

// template returns the series of a field. The tags of the field take
// precedence over the plugin-level tags. Fields with the same measurement and
// merged tags share a series, as they do in a metric.SeriesGrouper.
func (t *seriesTable) template(f *field) *seriesTemplate {
	merged := make(map[string]string, len(t.tags)+len(f.tags))
	maps.Copy(merged, t.tags)
	maps.Copy(merged, f.tags)

	// In case no measurement was specified we use "modbus" as default
	measurement := "modbus"
	if f.measurement != "" {
		measurement = f.measurement
	}

	key := measurement + "\x00" + tagsKey(merged)
	if tmpl, ok := t.byKey[key]; ok {
		return tmpl
	}
	tmpl := &seriesTemplate{metric: metric.New(measurement, merged, nil, time.Time{})}
	t.byKey[key] = tmpl
	return tmpl
}

// tagsKey returns a string that identifies a tag set independent of map order.
func tagsKey(tags map[string]string) string {
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(tags)) {
		b.WriteString(k)
		b.WriteByte('\x00')
		b.WriteString(tags[k])
		b.WriteByte('\x00')
	}
	return b.String()
}
