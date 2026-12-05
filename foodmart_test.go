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

package morel_test

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	foodmart "github.com/hydromatic/foodmart-data"

	"github.com/hydromatic/morel-go/internal/eval"
	"github.com/hydromatic/morel-go/internal/shell"
)

// dataSetScripts matches the scripts for which morel-java's harness
// binds its data sets, "foodmart" and "scott" (see the
// "loadDictionary" condition in morel-java's Script.java). morel-go
// binds "scott" for every script, and "foodmart" for these only, so
// that the environment that other scripts list does not have it.
var dataSetScripts = regexp.MustCompile(
	`^(blog|dual|dummy|dummy2|foreign|hybrid|logic|pretty` +
		`|spark|spark-disabled|spark-divergence` +
		`|spark-error|spark-exec|spark-live|spark-plan` +
		`|spark-plan-generated|such-that|triple)\.(sml|smli)$`)

// foodmartNullable are the columns, "table.column", whose type is
// an option. It is a copy of the list in morel-java's
// BuiltInDataSet.FOODMART. Other columns are not options, even
// where the database declares them nullable; none of them has an
// empty value.
var foodmartNullable = []string{
	"account.account_parent",
	"account.Custom_Members",
	"category.category_parent",
	"category.category_rollup",
	"customer.mi",
	"customer.address2",
	"customer.address3",
	"customer.address4",
	"employee.end_date",
	"promotion.start_date",
	"promotion.end_date",
	"reserve_employee.position_id",
	"reserve_employee.position_title",
	"reserve_employee.hire_date",
	"reserve_employee.end_date",
	"store.store_manager",
	"store.store_phone",
	"store.store_fax",
	"store.first_opened_date",
	"store.last_remodel_date",
	"store.store_sqft",
	"store.grocery_sqft",
	"store.frozen_sqft",
	"store.meat_sqft",
	"store_ragged.store_city",
	"store_ragged.store_manager",
	"store_ragged.store_phone",
	"store_ragged.store_fax",
	"store_ragged.first_opened_date",
	"store_ragged.last_remodel_date",
	"store_ragged.store_sqft",
	"store_ragged.grocery_sqft",
	"store_ragged.frozen_sqft",
	"store_ragged.meat_sqft",
	"time_by_day.fiscal_period",
	"warehouse.wa_address2",
	"warehouse.wa_address3",
	"warehouse.wa_address4",
	"warehouse.warehouse_owner_name",
	"warehouse.warehouse_phone",
	"warehouse.warehouse_fax",
}

// foodmartColumn is a column of a foodmart table as morel sees it:
// its name, lower-cased, its position in the CSV file, its Morel
// type, whether that type is an option, and whether it is a
// timestamp.
type foodmartColumn struct {
	name      string
	index     int
	morel     string
	nullable  bool
	timestamp bool
}

// foodmartColumns returns a table's columns in the order of their
// fields in a row, which is label order.
func foodmartColumns(table foodmart.Table) []foodmartColumn {
	columns := make([]foodmartColumn, len(table.Columns))
	for i, c := range table.Columns {
		columns[i] = foodmartColumn{
			name:  strings.ToLower(c.Name),
			index: i,
			morel: morelType(c.Type),
			nullable: slices.Contains(foodmartNullable,
				table.Name+"."+c.Name),
			timestamp: c.Type == "TIMESTAMP",
		}
	}
	slices.SortFunc(columns, func(a, b foodmartColumn) int {
		return strings.Compare(a.name, b.name)
	})
	return columns
}

// morelType returns the Morel type of a column of a given SQL type,
// as morel-java's JDBC adapter maps it.
func morelType(sqlType string) string {
	base, _, _ := strings.Cut(sqlType, "(")
	// lint: sort until '^\t}' where '^\tcase '
	switch base {
	case "BIGINT", "INTEGER", "SMALLINT":
		return "int"
	case "BOOLEAN":
		return "bool"
	case "DECIMAL":
		return "decimal"
	case "DOUBLE":
		return "real"
	default:
		// VARCHAR, DATE and TIMESTAMP.
		return "string"
	}
}

// foodmartRowType returns the Morel type of a table's rows, such as
// "{day:int, week_day:string}".
func foodmartRowType(columns []foodmartColumn) string {
	fields := make([]string, len(columns))
	for i, c := range columns {
		t := c.morel
		if c.nullable {
			t += " option"
		}
		fields[i] = c.name + ":" + t
	}
	return "{" + strings.Join(fields, ", ") + "}"
}

// foodmartRows reads the rows of every foodmart table, once per test
// process, on first use; scripts share them.
var foodmartRows = struct {
	sync.Mutex

	tables map[string][]eval.Val
}{tables: map[string][]eval.Val{}}

// readFoodmartTable returns a table's rows, reading them the first
// time. The data is embedded and tested, so a value that does not
// parse is a programming error, and panics.
func readFoodmartTable(table foodmart.Table,
	columns []foodmartColumn,
) []eval.Val {
	foodmartRows.Lock()
	defer foodmartRows.Unlock()
	if rows, ok := foodmartRows.tables[table.Name]; ok {
		return rows
	}
	records, err := table.ReadAll()
	if err != nil {
		panic(err)
	}
	rows := make([]eval.Val, len(records))
	for i, record := range records {
		row := make([]eval.Val, len(columns))
		for j, c := range columns {
			v, err := foodmartValue(c, record[c.index])
			if err != nil {
				panic(fmt.Sprintf("%s row %d: %v", table.Name, i+1, err))
			}
			row[j] = v
		}
		rows[i] = row
	}
	foodmartRows.tables[table.Name] = rows
	return rows
}

// foodmartValue converts a CSV field to a value of a column's Morel
// type, as morel-java's converters do (see its Converters.java). An
// empty field is NONE if the column is nullable. A date is its text,
// "1997-01-01"; a timestamp is its text to the second, "1998-01-07
// 00:00:00", where the CSV file has "1998-01-07 00:00:00.0". An int
// wider than 32 bits keeps its low 32 bits, as Java's `intValue()`
// does; `customer.account_num` has such values.
func foodmartValue(c foodmartColumn, s string) (eval.Val, error) {
	if c.nullable {
		if s == "" {
			return eval.NoneVal, nil
		}
		c.nullable = false
		v, err := foodmartValue(c, s)
		if err != nil {
			return nil, err
		}
		return eval.SomeVal(v), nil
	}
	if s == "" {
		return nil, fmt.Errorf("%s: empty value in a column that is "+
			"not an option", c.name)
	}
	// lint: sort until '^\t}' where '^\tcase '
	switch c.morel {
	case "bool":
		b, err := strconv.ParseBool(s)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.name, err)
		}
		return b, nil
	case "decimal":
		d, ok := eval.DecParseExact(s)
		if !ok {
			return nil, fmt.Errorf("%s: bad decimal %q", c.name, s)
		}
		return d, nil
	case "int":
		i, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.name, err)
		}
		return int32(i), nil //nolint:gosec // truncates, as Java does
	case "real":
		// A double, narrowed, as Java's `floatValue()` narrows it.
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.name, err)
		}
		return float32(f), nil
	default:
		if c.timestamp {
			s, _, _ = strings.Cut(s, ".")
		}
		return s, nil
	}
}

// bindFoodmart binds "foodmart" in a kernel: a record with a field
// for each table of the foodmart-data module, whose rows are read
// when first needed.
func bindFoodmart(t *testing.T, kernel *shell.Kernel) {
	t.Helper()
	tables := make([]shell.DataSetTable, len(foodmart.Tables))
	for i, table := range foodmart.Tables {
		columns := foodmartColumns(table)
		tables[i] = shell.DataSetTable{
			Name:    strings.ToLower(table.Name),
			RowType: foodmartRowType(columns),
			Rows: func() []eval.Val {
				return readFoodmartTable(table, columns)
			},
		}
	}
	err := kernel.BindDataSet("foodmart", tables)
	if err != nil {
		t.Fatal(err)
	}
}

// TestFoodmart checks that every value in every foodmart table
// converts to its column's type, and that the columns that are not
// options have no empty values.
func TestFoodmart(t *testing.T) {
	if testing.Short() {
		t.Skip("reads every row of foodmart")
	}
	for _, table := range foodmart.Tables {
		columns := foodmartColumns(table)
		rows := readFoodmartTable(table, columns)
		if len(rows) == 0 {
			t.Errorf("%s: no rows", table.Name)
		}
	}
}
