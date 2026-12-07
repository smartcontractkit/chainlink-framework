package jsonbquery

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/smartcontractkit/chainlink-common/pkg/types/query"
	"github.com/smartcontractkit/chainlink-common/pkg/types/query/primitives"
)

func TestJSONPathExpr(t *testing.T) {
	t.Parallel()

	got, err := JSONPathExpr("data", "a")
	require.NoError(t, err)
	assert.Equal(t, "data->>'a'", got)

	got, err = JSONPathExpr("data", "a.b_c.d")
	require.NoError(t, err)
	assert.Equal(t, "data->'a'->'b_c'->>'d'", got)

	for _, bad := range []string{"", "a.", ".a", "a..b", "a1", "a'; DROP TABLE x; --", "a-b"} {
		_, err = JSONPathExpr("data", bad)
		assert.Error(t, err, bad)
	}
}

func TestBuilder_Condition(t *testing.T) {
	t.Parallel()

	expr := query.And(
		query.Comparator("seq", primitives.ValueComparator{Value: uint64(5), Operator: primitives.Gte}),
		query.Or(
			query.Comparator("x.name", primitives.ValueComparator{Value: "foo", Operator: primitives.Eq},
				primitives.ValueComparator{Value: "bar", Operator: primitives.Neq}),
			query.Timestamp(1_700_000_000_000, primitives.Lt),
		),
		query.Confidence(primitives.Finalized),
	)

	t.Run("defaults", func(t *testing.T) {
		t.Parallel()
		args := []any{"addr"}
		argCount := 2
		got, err := Builder{}.Condition(expr, &args, &argCount)
		require.NoError(t, err)
		assert.Equal(t,
			"((CAST(data->>'seq' AS numeric) >= $2) AND ((data->'x'->>'name' = $3 AND data->'x'->>'name' != $4) OR block_timestamp < $5) AND TRUE)",
			got)
		assert.Equal(t, []any{"addr", uint64(5), "foo", "bar", uint64(1_700_000_000_000)}, args)
		assert.Equal(t, 6, argCount)
	})

	t.Run("custom", func(t *testing.T) {
		t.Parallel()
		b := Builder{
			DataColumn:         "payload",
			TimestampColumn:    "ts",
			NormalizeTimestamp: func(ts uint64) uint64 { return ts / 1000 },
		}
		var args []any
		argCount := 1
		got, err := b.Condition(query.Timestamp(1_700_000_000_000, primitives.Gt), &args, &argCount)
		require.NoError(t, err)
		assert.Equal(t, "ts > $1", got)
		assert.Equal(t, []any{uint64(1_700_000_000)}, args)

		got, err = b.Condition(query.Comparator("a", primitives.ValueComparator{Value: "v", Operator: primitives.Eq}), &args, &argCount)
		require.NoError(t, err)
		assert.Equal(t, "(payload->>'a' = $2)", got)
	})

	t.Run("errors", func(t *testing.T) {
		t.Parallel()
		var args []any
		argCount := 1

		_, err := Builder{}.Condition(query.Expression{BoolExpression: query.BoolExpression{
			Expressions:  []query.Expression{query.Confidence(primitives.Finalized)},
			BoolOperator: query.AND,
		}}, &args, &argCount)
		require.ErrorContains(t, err, "at least 2 expressions")

		_, err = Builder{}.Condition(query.Comparator("bad-name", primitives.ValueComparator{Value: 1}), &args, &argCount)
		require.ErrorContains(t, err, "invalid field name bad-name")

		_, err = Builder{}.Condition(query.TxHash("0x01"), &args, &argCount)
		require.ErrorContains(t, err, "unsupported primitive type")
	})
}

func TestOperatorSQL(t *testing.T) {
	t.Parallel()
	for op, want := range map[primitives.ComparisonOperator]string{
		primitives.Eq: "=", primitives.Neq: "!=", primitives.Gt: ">", primitives.Gte: ">=", primitives.Lt: "<", primitives.Lte: "<=",
		primitives.ComparisonOperator(255): "=",
	} {
		assert.Equal(t, want, OperatorSQL(op))
	}
}
