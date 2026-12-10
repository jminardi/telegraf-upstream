package modbus

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/influxdata/telegraf/testutil"
)

// fieldTags collects the tags of every field of a request set, keyed by field
// name, so a test can state what it expects without knowing how the fields
// were split across requests.
func fieldTags(t *testing.T, m *Modbus) map[string]map[string]string {
	t.Helper()

	require.Len(t, m.requests, 1)
	set, found := m.requests[1]
	require.True(t, found, "expected requests for slave 1")

	tags := make(map[string]map[string]string)
	for _, requests := range [][]request{set.coil, set.discrete, set.holding, set.input} {
		for _, r := range requests {
			for _, f := range r.fields {
				tags[f.name] = f.tags
			}
		}
	}
	return tags
}

func TestTagInputTypePerRequest(t *testing.T) {
	newPlugin := func(tag bool) *Modbus {
		return &Modbus{
			Name:              "Test",
			Controller:        "tcp://localhost:1502",
			ConfigurationType: "request",
			TagInputType:      tag,
			Log:               testutil.Logger{},
			configurationPerRequest: configurationPerRequest{
				Requests: []requestDefinition{
					{
						SlaveID:      1,
						ByteOrder:    "ABCD",
						RegisterType: "holding",
						Fields: []requestFieldDefinition{
							{Name: "plain", Address: 0, InputType: "UINT16"},
							{Name: "wide", Address: 1, InputType: "INT64"},
							{Name: "scaled", Address: 5, InputType: "UINT16", Scale: 0.1},
						},
					},
					{
						SlaveID:      1,
						RegisterType: "coil",
						Fields:       []requestFieldDefinition{{Name: "bit", Address: 0}},
					},
				},
			},
		}
	}

	plugin := newPlugin(true)
	require.NoError(t, plugin.Init())

	tags := fieldTags(t, plugin)
	require.Equal(t, map[string]string{inputTypeTag: "UINT16"}, tags["plain"])
	require.Equal(t, map[string]string{inputTypeTag: "INT64"}, tags["wide"])
	// A scaled value leaves the range of its register, so the register type no
	// longer describes it.
	require.Contains(t, tags, "scaled")
	require.Empty(t, tags["scaled"])
	// A coil carries a single bit, which the UINT16 conversion hides.
	require.Equal(t, map[string]string{inputTypeTag: "BOOL"}, tags["bit"])

	// The option is opt-in: without it the metrics are untouched.
	plugin = newPlugin(false)
	require.NoError(t, plugin.Init())
	untagged := fieldTags(t, plugin)
	require.Len(t, untagged, 4)
	for name, tags := range untagged {
		require.Emptyf(t, tags, "field %q should not be tagged", name)
	}
}

func TestTagInputTypePerMetric(t *testing.T) {
	shared := map[string]string{"device": "a"}

	plugin := &Modbus{
		Name:              "Test",
		Controller:        "tcp://localhost:1502",
		ConfigurationType: "metric",
		TagInputType:      true,
		Log:               testutil.Logger{},
		configurationPerMetric: configurationPerMetric{
			Metrics: []metricDefinition{
				{
					SlaveID:   1,
					ByteOrder: "ABCD",
					Fields: []metricFieldDefinition{
						{Name: "plain", Address: 0, RegisterType: "holding", InputType: "UINT16"},
						{Name: "scaled", Address: 5, RegisterType: "holding", InputType: "UINT16", Scale: 0.1},
						{Name: "bit", Address: 0, RegisterType: "coil"},
					},
					Tags: shared,
				},
			},
		},
	}
	require.NoError(t, plugin.Init())

	tags := fieldTags(t, plugin)
	require.Equal(t, map[string]string{"device": "a", inputTypeTag: "UINT16"}, tags["plain"])
	require.Equal(t, map[string]string{"device": "a"}, tags["scaled"])
	require.Equal(t, map[string]string{"device": "a", inputTypeTag: "BOOL"}, tags["bit"])

	// This configuration style hands every field of a metric the same tag map,
	// so tagging one field must not tag the others.
	require.Equal(t, map[string]string{"device": "a"}, shared)
}

func TestTagInputTypePerRegister(t *testing.T) {
	plugin := &Modbus{
		Name:              "Test",
		Controller:        "tcp://localhost:1502",
		ConfigurationType: "register",
		TagInputType:      true,
		Log:               testutil.Logger{},
		configurationOriginal: configurationOriginal{
			SlaveID: 1,
			Coils:   []fieldDefinition{{Name: "bit", Address: []uint16{0}}},
			HoldingRegisters: []fieldDefinition{
				// This style requires a scale on every numeric register, so an
				// unscaled register is written with a scale of 1.0.
				{Name: "plain", ByteOrder: "AB", DataType: "UINT16", Scale: 1.0, Address: []uint16{0}},
				{Name: "scaled", ByteOrder: "AB", DataType: "UFIXED", Scale: 0.1, Address: []uint16{2}},
				{Name: "flag", ByteOrder: "AB", DataType: "BIT", Bit: 2, Address: []uint16{1}},
			},
		},
	}
	require.NoError(t, plugin.Init())

	tags := fieldTags(t, plugin)
	require.Equal(t, map[string]string{inputTypeTag: "BOOL"}, tags["bit"])
	require.Equal(t, map[string]string{inputTypeTag: "UINT16"}, tags["plain"])
	require.Contains(t, tags, "scaled")
	require.Empty(t, tags["scaled"])
	require.Equal(t, map[string]string{inputTypeTag: "BIT"}, tags["flag"])
}
