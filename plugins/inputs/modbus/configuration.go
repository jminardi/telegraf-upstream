package modbus

import (
	"fmt"
	"maps"
)

const (
	maxQuantityDiscreteInput    = uint16(2000)
	maxQuantityCoils            = uint16(2000)
	maxQuantityInputRegisters   = uint16(125)
	maxQuantityHoldingRegisters = uint16(125)
)

// inputTypeTag names the tag written when the tag_input_type option is
// enabled. Its value is the register type of the field, e.g. UINT16.
const inputTypeTag = "modbus_input_type"

// untypedInputType is the register type reported for coils and discrete
// inputs. They carry a single bit, but are converted to UINT16 unless the
// field asks for BOOL, which loses that fact.
const untypedInputType = "BOOL"

type configuration interface {
	check() error
	process() (map[byte]requestSet, error)
	sampleConfigPart() string
}

// tagInputType records the register type of a field in a tag. The converters
// widen every register to INT64, UINT64 or FLOAT64, so a consumer of the metric
// cannot tell a 16-bit register from a 64-bit one without it.
//
// The tag is not set for scaled fields. Scaling takes the value out of the
// register's range, so the register type no longer describes it.
func (f *field) tagInputType(inputType string) {
	// Copy the map instead of writing in place, because several configuration
	// styles hand every field of a metric the same tag map.
	tags := make(map[string]string, len(f.tags)+1)
	maps.Copy(tags, f.tags)
	tags[inputTypeTag] = inputType
	f.tags = tags
}

func removeDuplicates(elements []uint16) []uint16 {
	encountered := make(map[uint16]bool, len(elements))
	result := make([]uint16, 0, len(elements))

	for _, addr := range elements {
		if !encountered[addr] {
			encountered[addr] = true
			result = append(result, addr)
		}
	}

	return result
}

func normalizeInputDatatype(dataType string) (string, error) {
	switch dataType {
	case "BIT", "INT8L", "INT8H", "UINT8L", "UINT8H",
		"INT16", "UINT16", "INT32", "UINT32", "INT64", "UINT64",
		"FLOAT16", "FLOAT32", "FLOAT64", "FLOAT_DEC_8E24M", "FLOAT_UDEC_8E24M",
		"BCD16", "BCD32", "BCD64", "STRING":
		return dataType, nil
	}
	return "unknown", fmt.Errorf("unknown input type %q", dataType)
}

func normalizeOutputDatatype(dataType string) (string, error) {
	switch dataType {
	case "", "native":
		return "native", nil
	case "INT64", "UINT64", "FLOAT64", "STRING":
		return dataType, nil
	}
	return "unknown", fmt.Errorf("unknown output type %q", dataType)
}

func normalizeByteOrder(byteOrder string) (string, error) {
	switch byteOrder {
	case "ABCD", "MSW-BE", "MSW": // Big endian (Motorola)
		return "ABCD", nil
	case "BADC", "MSW-LE": // Big endian with bytes swapped
		return "BADC", nil
	case "CDAB", "LSW-BE": // Little endian with bytes swapped
		return "CDAB", nil
	case "DCBA", "LSW-LE", "LSW": // Little endian (Intel)
		return "DCBA", nil
	}
	return "unknown", fmt.Errorf("unknown byte-order %q", byteOrder)
}
