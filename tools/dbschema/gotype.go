package main

import (
	"fmt"
	"strings"
)

// goTypeOf returns the Go type of the values of a column of the SQL type sqlType (as
// `tables` holds it) and the import path of its package (Import, "" for none). It is the non-null
// type sqlc generates with pgx/v5 for the column, except for an enum, which is a string
// here, and timestamp and date, which are time.Time. An array is a slice of its element
// type. An unknown type is an error.
func goTypeOf(sqlType string) (goType, error) {
	if elem, ok := strings.CutSuffix(sqlType, "[]"); ok {
		g, err := goTypeOf(elem)
		if err != nil {
			return goType{}, err
		}
		g.Type = "[]" + g.Type
		return g, nil
	}
	switch sqlType {
	case "text", "character varying", "varchar", "character", "char", "bpchar", "citext", "name", "enum":
		return goType{Type: "string"}, nil
	case "boolean", "bool":
		return goType{Type: "bool"}, nil
	case "uuid":
		return goType{Type: "uuid.UUID", Import: "github.com/google/uuid"}, nil
	case "smallint", "int2":
		return goType{Type: "int16"}, nil
	case "integer", "int", "int4":
		return goType{Type: "int32"}, nil
	case "bigint", "int8":
		return goType{Type: "int64"}, nil
	case "real", "float4":
		return goType{Type: "float32"}, nil
	case "double precision", "float8":
		return goType{Type: "float64"}, nil
	case "timestamp", "timestamp with time zone", "timestamp without time zone", "timestamptz", "date":
		return goType{Type: "time.Time", Import: "time"}, nil
	case "bytea", "json", "jsonb":
		return goType{Type: "[]byte"}, nil
	case "numeric", "decimal":
		return goType{Type: "pgtype.Numeric", Import: "github.com/jackc/pgx/v5/pgtype"}, nil
	case "interval":
		return goType{Type: "pgtype.Interval", Import: "github.com/jackc/pgx/v5/pgtype"}, nil
	case "inet":
		return goType{Type: "netip.Addr", Import: "net/netip"}, nil
	case "cidr":
		return goType{Type: "netip.Prefix", Import: "net/netip"}, nil
	}
	return goType{}, fmt.Errorf("unknown SQL type %q: add it to goTypeOf or give the column a `column:` override in sqlc.yaml", sqlType)
}
