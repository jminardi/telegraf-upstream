package modbus

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tbrandon/mbserver"

	"github.com/influxdata/telegraf/config"
	"github.com/influxdata/telegraf/testutil"
)

// qualityPlugin polls one holding register, one scaled holding register and one
// coil on slave 1, using the metric configuration style.
func qualityPlugin(controller string, tagQuality bool) *Modbus {
	return &Modbus{
		Name:              "Test",
		Controller:        controller,
		Timeout:           config.Duration(200 * time.Millisecond),
		ConfigurationType: "metric",
		TagQuality:        tagQuality,
		Log:               testutil.Logger{Quiet: true},
		configurationPerMetric: configurationPerMetric{
			Metrics: []metricDefinition{
				{
					SlaveID:   1,
					ByteOrder: "ABCD",
					Fields: []metricFieldDefinition{
						{Name: "plain", Address: 0, RegisterType: "holding", InputType: "UINT16"},
						{Name: "scaled", Address: 1, RegisterType: "holding", InputType: "INT16", Scale: 0.1},
						{Name: "bit", Address: 0, RegisterType: "coil"},
					},
					Tags: map[string]string{"device": "a"},
				},
			},
		},
	}
}

// byField flattens the gathered metrics into field name -> (value, tags).
func byField(acc *testutil.Accumulator) (map[string]any, map[string]map[string]string) {
	values := make(map[string]any)
	tags := make(map[string]map[string]string)
	for _, m := range acc.GetTelegrafMetrics() {
		for _, f := range m.FieldList() {
			values[f.Key] = f.Value
			tags[f.Key] = m.Tags()
		}
	}
	return values, tags
}

func TestTagQualityGood(t *testing.T) {
	serv := mbserver.NewServer()
	require.NoError(t, serv.ListenTCP("localhost:1502"))
	defer serv.Close()
	serv.HoldingRegisters[0] = 42
	serv.HoldingRegisters[1] = 123

	plugin := qualityPlugin("tcp://localhost:1502", true)
	require.NoError(t, plugin.Init())

	var acc testutil.Accumulator
	require.NoError(t, plugin.Gather(&acc))
	require.Empty(t, acc.Errors)

	values, tags := byField(&acc)
	require.Len(t, values, 3)
	require.Equal(t, uint64(42), values["plain"])
	require.InDelta(t, 12.3, values["scaled"], 1e-9)
	for name, ftags := range tags {
		require.Equalf(t, qualityGood, ftags[qualityTag], "field %q", name)
	}
}

func TestTagQualityDisabledAddsNothing(t *testing.T) {
	serv := mbserver.NewServer()
	require.NoError(t, serv.ListenTCP("localhost:1502"))
	defer serv.Close()

	plugin := qualityPlugin("tcp://localhost:1502", false)
	require.NoError(t, plugin.Init())

	var acc testutil.Accumulator
	require.NoError(t, plugin.Gather(&acc))
	_, tags := byField(&acc)
	require.Len(t, tags, 3)
	for name, ftags := range tags {
		require.NotContainsf(t, ftags, qualityTag, "field %q", name)
	}

	// Without the option an unreachable device still produces nothing.
	plugin = qualityPlugin("tcp://localhost:1", false)
	require.NoError(t, plugin.Init())
	acc = testutil.Accumulator{}
	require.Error(t, plugin.Gather(&acc))
	require.Empty(t, acc.GetTelegrafMetrics())
}

func TestTagQualityUnreachable(t *testing.T) {
	// The types a successful read produces, for comparison.
	serv := mbserver.NewServer()
	require.NoError(t, serv.ListenTCP("localhost:1502"))
	reader := qualityPlugin("tcp://localhost:1502", true)
	require.NoError(t, reader.Init())
	var good testutil.Accumulator
	require.NoError(t, reader.Gather(&good))
	serv.Close()
	readValues, _ := byField(&good)

	// Nothing listens on port 1, so connecting fails.
	plugin := qualityPlugin("tcp://localhost:1", true)
	require.NoError(t, plugin.Init())

	var acc testutil.Accumulator
	require.Error(t, plugin.Gather(&acc))

	values, tags := byField(&acc)
	require.Len(t, values, 3, "every configured field is reported")
	// Placeholders have the type a real read would produce.
	for name, v := range readValues {
		require.IsTypef(t, v, values[name], "field %q", name)
	}
	require.Equal(t, uint64(0), values["plain"])
	require.Equal(t, float64(0), values["scaled"])
	for name, ftags := range tags {
		require.Equalf(t, qualityNoCommunication, ftags[qualityTag], "field %q", name)
		require.Equalf(t, "a", ftags["device"], "field %q keeps its tags", name)
	}
}

func TestTagQualityDeviceException(t *testing.T) {
	serv := mbserver.NewServer()
	require.NoError(t, serv.ListenTCP("localhost:1502"))
	defer serv.Close()

	// Refuse coil reads with an exception; the device answered, so this is a
	// device failure rather than a communication failure.
	serv.RegisterFunctionHandler(1,
		func(*mbserver.Server, mbserver.Framer) ([]byte, *mbserver.Exception) {
			return []byte{1, 0}, &mbserver.IllegalDataAddress
		},
	)

	plugin := qualityPlugin("tcp://localhost:1502", true)
	require.NoError(t, plugin.Init())

	var acc testutil.Accumulator
	require.NoError(t, plugin.Gather(&acc))
	require.Len(t, acc.Errors, 1)

	values, tags := byField(&acc)
	require.Len(t, values, 3)
	for name, ftags := range tags {
		require.Equalf(t, qualityDeviceFailure, ftags[qualityTag], "field %q", name)
	}
}
