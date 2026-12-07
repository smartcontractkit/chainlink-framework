// Package jsonbquery translates chainlink-common query.Expression filters into Postgres WHERE clauses
// over events stored as a JSONB data column plus a block timestamp column.
//
// It is chain-agnostic; chains that index events into Postgres with this shape (e.g. Aptos, Sui) can share it.
package jsonbquery

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/smartcontractkit/chainlink-common/pkg/types/query"
	"github.com/smartcontractkit/chainlink-common/pkg/types/query/primitives"
)

const (
	DefaultDataColumn      = "data"
	DefaultTimestampColumn = "block_timestamp"
)

// Builder builds SQL conditions from query expressions.
// The zero value is ready to use and targets the default column names.
type Builder struct {
	// DataColumn is the JSONB column that Comparator field paths are resolved against. Defaults to DefaultDataColumn.
	DataColumn string
	// TimestampColumn is the column Timestamp primitives compare against. Defaults to DefaultTimestampColumn.
	TimestampColumn string
	// NormalizeTimestamp, if set, maps a Timestamp primitive's value to the unit stored in TimestampColumn.
	NormalizeTimestamp func(uint64) uint64
}

// Condition returns a SQL condition for expr. Placeholder values are appended to args, and placeholders are numbered
// starting at *argCount ($N), which is advanced for each one used.
//
// Comparator names are dot-separated JSON paths into DataColumn; uint64 values are compared numerically.
// Confidence primitives always match. Boolean expressions must have at least two sub-expressions.
func (b Builder) Condition(expr query.Expression, args *[]any, argCount *int) (string, error) {
	if !expr.IsPrimitive() {
		if len(expr.BoolExpression.Expressions) < 2 {
			return "", errors.New("boolean expression must have at least 2 expressions")
		}

		subConditions := make([]string, 0, len(expr.BoolExpression.Expressions))
		for _, subExpr := range expr.BoolExpression.Expressions {
			subCond, err := b.Condition(subExpr, args, argCount)
			if err != nil {
				return "", err
			}
			subConditions = append(subConditions, subCond)
		}

		operator := " AND "
		if expr.BoolExpression.BoolOperator == query.OR {
			operator = " OR "
		}
		return "(" + strings.Join(subConditions, operator) + ")", nil
	}

	switch v := expr.Primitive.(type) {
	case *primitives.Comparator:
		jsonPath, err := JSONPathExpr(b.dataColumn(), v.Name)
		if err != nil {
			return "", fmt.Errorf("invalid field name %s: %w", v.Name, err)
		}

		conditions := make([]string, 0, len(v.ValueComparators))
		for _, valueCmp := range v.ValueComparators {
			lhs := jsonPath
			if _, ok := valueCmp.Value.(uint64); ok {
				lhs = fmt.Sprintf("CAST(%s AS numeric)", jsonPath)
			}
			conditions = append(conditions, fmt.Sprintf("%s %s $%d", lhs, OperatorSQL(valueCmp.Operator), *argCount))
			*args = append(*args, valueCmp.Value)
			*argCount++
		}
		return "(" + strings.Join(conditions, " AND ") + ")", nil

	case *primitives.Timestamp:
		ts := v.Timestamp
		if b.NormalizeTimestamp != nil {
			ts = b.NormalizeTimestamp(ts)
		}
		condition := fmt.Sprintf("%s %s $%d", b.timestampColumn(), OperatorSQL(v.Operator), *argCount)
		*args = append(*args, ts)
		*argCount++
		return condition, nil

	case *primitives.Confidence:
		// Confidence filters are not applicable to indexed events.
		return "TRUE", nil

	default:
		return "", fmt.Errorf("unsupported primitive type: %T", expr.Primitive)
	}
}

func (b Builder) dataColumn() string {
	if b.DataColumn == "" {
		return DefaultDataColumn
	}
	return b.DataColumn
}

func (b Builder) timestampColumn() string {
	if b.TimestampColumn == "" {
		return DefaultTimestampColumn
	}
	return b.TimestampColumn
}

var validJSONPathPattern = regexp.MustCompile(`^[a-zA-Z_]+(\.[a-zA-Z_]+)*$`)

// JSONPathExpr returns a Postgres JSONB accessor expression selecting the dot-separated path within baseField as text,
// e.g. JSONPathExpr("data", "a.b") == "data->'a'->>'b'". path may contain only letters and underscores separated by dots.
func JSONPathExpr(baseField string, path string) (string, error) {
	if !validJSONPathPattern.MatchString(path) {
		return "", fmt.Errorf("invalid json path: %s (must contain only letters separated by dots)", path)
	}

	parts := strings.Split(path, ".")
	var sb strings.Builder
	sb.WriteString(baseField)
	for i, part := range parts {
		if i == len(parts)-1 {
			sb.WriteString("->>'")
		} else {
			sb.WriteString("->'")
		}
		sb.WriteString(part)
		sb.WriteString("'")
	}
	return sb.String(), nil
}

// OperatorSQL returns the SQL operator for op, defaulting to "=" for unknown operators.
func OperatorSQL(op primitives.ComparisonOperator) string {
	switch op {
	case primitives.Eq:
		return "="
	case primitives.Neq:
		return "!="
	case primitives.Gt:
		return ">"
	case primitives.Gte:
		return ">="
	case primitives.Lt:
		return "<"
	case primitives.Lte:
		return "<="
	default:
		return "="
	}
}
