// Licensed to Julian Hyde under one or more contributor license
// agreements.  See the NOTICE file distributed with this work
// for additional information regarding copyright ownership.
// Julian Hyde licenses this file to you under the Apache
// License, Version 2.0 (the "License"); you may not use this
// file except in compliance with the License.  You may obtain a
// copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND,
// either express or implied.  See the License for the specific
// language governing permissions and limitations under the
// License.

package compile

import (
	"reflect"
	"sort"

	"github.com/hydromatic/morel-go/internal/ast"
	"github.com/hydromatic/morel-go/internal/token"
)

// orderRecordWarning is the warning for sorting on a record whose
// fields are written in other than alphabetical order. A record
// compares field by field in label order, not in the order the
// fields were written, so "order {e.name, e.deptno}" sorts first by
// "deptno".
const orderRecordWarning = "Sorting on a record whose fields are not " +
	"in alphabetical order. Sort order may not be what you expect."

// checkOrderRecords warns about each record expression in an
// "order" key whose fields, taken in label order, are not in the
// order they were written.
func (r *typeResolver) checkOrderRecords(e ast.Expr) {
	forEachRecord(reflect.ValueOf(e), func(rec *ast.Record) {
		if rec.Base != nil {
			// "{e replace ...}" names only the fields it changes.
			return
		}
		fields := append([]ast.Field(nil), rec.Fields...)
		for i := range fields {
			if fields[i].Label == "" {
				// "{e.name}" takes its label from the expression.
				fields[i].Label = implicitLabel(fields[i].Exp)
			}
		}
		sort.SliceStable(fields, func(i, j int) bool {
			return fields[i].Label < fields[j].Label
		})
		for i := 1; i < len(fields); i++ {
			if posBefore(fields[i].Exp.Span().Start,
				fields[i-1].Exp.Span().Start) {
				r.warnings = append(r.warnings,
					Warning{Span: rec.Span(), Msg: orderRecordWarning})
				return
			}
		}
	})
}

// posBefore reports whether a source position precedes another.
func posBefore(a, b token.Pos) bool {
	return a.Line < b.Line || a.Line == b.Line && a.Col < b.Col
}

// forEachRecord calls f for each record expression in an AST
// value, outermost first, looking through every field of every
// node.
func forEachRecord(v reflect.Value, f func(*ast.Record)) {
	// lint: sort until '^\t}' where '^\tcase '
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() {
			return
		}
		if rec, ok := reflect.TypeAssert[*ast.Record](v); ok {
			f(rec)
		}
		forEachRecord(v.Elem(), f)
	case reflect.Slice:
		for i := range v.Len() {
			forEachRecord(v.Index(i), f)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				forEachRecord(v.Field(i), f)
			}
		}
	default:
	}
}
