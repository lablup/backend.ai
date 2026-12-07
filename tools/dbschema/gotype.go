package main

import (
	"fmt"
	"strings"
)

// goTypeOf returns the Go type of the values of a column of the SQL type sqlType (as
// `tables` holds it) and the import path of its package (Import, "" for none). It is the non-null
// type sqlc generates with pgx/v5 for the column, except for an enum and a pg_lsn, which are
// strings here, and timestamp and date, which are time.Time. An array is a slice of its element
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
	case "text", "varchar", "bpchar", "citext", "name", "enum", "pg_lsn":
		return goType{Type: "string"}, nil
	case "bool":
		return goType{Type: "bool"}, nil
	case "uuid":
		return goType{Type: "uuid.UUID", Import: "github.com/google/uuid"}, nil
	case "int2":
		return goType{Type: "int16"}, nil
	case "int4":
		return goType{Type: "int32"}, nil
	case "int8":
		return goType{Type: "int64"}, nil
	case "float4":
		return goType{Type: "float32"}, nil
	case "float8":
		return goType{Type: "float64"}, nil
	case "timestamp", "timestamptz", "date":
		return goType{Type: "time.Time", Import: "time"}, nil
	case "bytea", "json", "jsonb":
		return goType{Type: "[]byte"}, nil
	case "numeric":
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
