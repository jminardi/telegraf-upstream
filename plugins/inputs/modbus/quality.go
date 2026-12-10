package modbus

import (
	"errors"
	"maps"
	"strconv"
	"time"

	mb "github.com/grid-x/modbus"

	"github.com/influxdata/telegraf"
	"github.com/influxdata/telegraf/metric"
)

// qualityTag names the tag written when the tag_quality option is enabled. Its
// values are the names of the OPC UA status codes with the same meaning.
const qualityTag = "quality"

const (
	qualityGood            = "Good"
	qualityNoCommunication = "Bad_NoCommunication"
	qualityDeviceFailure   = "Bad_DeviceFailure"
)

// qualityFor maps a failed read to the status its fields are reported with. A
// Modbus exception means the device answered and refused; anything else means
// it could not be reached.
func qualityFor(err error) string {
	var mbErr *mb.Error
	if errors.As(err, &mbErr) {
		return qualityDeviceFailure
	}
	return qualityNoCommunication
}

// addUnread reports the fields of a slave that could not be read.
//
// A metric cannot carry a status without a value, so each field carries a
// placeholder, which is the result of its converter for all-zero registers.
// The name and output type of the field are therefore the same as for a
// successful read. The quality tag marks the value as not being a reading.
func (m *Modbus) addUnread(acc telegraf.Accumulator, slaveID byte, requests requestSet, quality string) {
	if !m.TagQuality {
		return
	}

	timestamp := time.Now()
	grouper := metric.NewSeriesGrouper()
	tags := map[string]string{
		"name":     m.Name,
		"slave_id": strconv.Itoa(int(slaveID)),
		qualityTag: quality,
	}

	for _, set := range []struct {
		registerType string
		requests     []request
		bits         bool
	}{
		{cCoils, requests.coil, true},
		{cDiscreteInputs, requests.discrete, true},
		{cHoldingRegisters, requests.holding, false},
		{cInputRegisters, requests.input, false},
	} {
		if !m.ExcludeRegisterTypeTag {
			tags["type"] = set.registerType
		}
		collectPlaceholders(grouper, timestamp, tags, set.requests, set.bits)
	}

	for _, x := range grouper.Metrics() {
		acc.AddMetric(x)
	}
}

// addUnreadExcept reports every slave not in done as unread.
func (m *Modbus) addUnreadExcept(acc telegraf.Accumulator, done map[byte]bool, quality string) {
	for slaveID, requests := range m.requests {
		if !done[slaveID] {
			m.addUnread(acc, slaveID, requests, quality)
		}
	}
}

func collectPlaceholders(grouper *metric.SeriesGrouper, timestamp time.Time, tags map[string]string, requests []request, bits bool) {
	for _, request := range requests {
		for _, field := range request.fields {
			raw := []byte{0}
			if !bits {
				raw = make([]byte, 2*int(field.length)) // registers are 16bit = 2 byte
			}

			ftags := make(map[string]string, len(tags)+len(field.tags))
			maps.Copy(ftags, tags)
			maps.Copy(ftags, field.tags)
			measurement := "modbus"
			if field.measurement != "" {
				measurement = field.measurement
			}

			grouper.Add(measurement, ftags, timestamp, field.name, field.converter(raw))
		}
	}
}
