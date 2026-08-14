package generator

import (
	"fmt"
	"strings"
)

// seedValueExpr returns a Go expression producing a deterministic sample value
// for the field, varying with the loop index i.
func seedValueExpr(f Field) string {
	switch f.GoType {
	case "int":
		return "i"
	case "int64":
		return "int64(i)"
	case "float64":
		return "float64(i)"
	case "bool":
		return "i%2 == 0"
	case "time.Time":
		return "time.Now().UTC()"
	case "map[string]any":
		return "map[string]any{}"
	default: // string / uuid / foreign key
		return fmt.Sprintf("fmt.Sprintf(%q, i)", f.JSONName+" %d")
	}
}

// seedAssignments renders the struct literal field lines for SampleData and
// reports whether the fmt and time imports are needed.
func seedAssignments(fields []Field) (string, bool, bool) {
	var b strings.Builder
	needFmt, needTime := false, false
	for _, f := range fields {
		switch f.GoType {
		case "time.Time":
			needTime = true
		case "int", "int64", "float64", "bool", "map[string]any":
		default:
			needFmt = true
		}
		fmt.Fprintf(&b, "\t\t\t%s: %s,\n", f.Name, seedValueExpr(f))
	}
	return strings.TrimRight(b.String(), "\n"), needFmt, needTime
}

// kitSeedFile returns the domain's deterministic sample-data generator and a
// Seed helper that inserts records through the service.
func kitSeedFile(pkg, typeName string, fields []Field) string {
	assigns, needFmt, needTime := seedAssignments(fields)
	imports := "\t\"context\"\n"
	if needFmt {
		imports += "\t\"fmt\"\n"
	}
	if needTime {
		imports += "\t\"time\"\n"
	}
	return fmt.Sprintf(`package %[1]s

import (
%[4]s)

// SampleData returns n deterministic sample %[2]s records for local seeding.
func SampleData(n int) []%[2]s {
	out := make([]%[2]s, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, %[2]s{
%[3]s
		})
	}
	return out
}

// Seed inserts n sample records through the service. Intended for local
// development only.
func Seed(ctx context.Context, s Service, n int) error {
	for _, item := range SampleData(n) {
		it := item
		if err := s.Create(ctx, &it); err != nil {
			return err
		}
	}
	return nil
}
`, pkg, typeName, assigns, imports)
}

// kitSeedCmdFile returns a standalone cmd that opens the database and seeds the
// domain with n sample records (`go run ./cmd/seed-<domain> -n 50`).
func kitSeedCmdFile(module, pkg, database string) string {
	return fmt.Sprintf(`package main

import (
	"context"
	"flag"

	"github.com/sirupsen/logrus"

	"%[1]s/config"
	"%[1]s/internal/%[2]s"
	db "%[1]s/pkg/database/%[3]s"
)

func main() {
	n := flag.Int("n", 20, "number of records to seed")
	flag.Parse()

	cfg := config.Load()
	database, err := db.Open(%[4]s)
	if err != nil {
		logrus.Fatalf("connect database: %%v", err)
	}

	service := %[2]s.NewService(%[2]s.NewRepository(database), nil)
	if err := service.AutoMigrate(context.Background()); err != nil {
		logrus.Fatalf("migrate: %%v", err)
	}
	if err := %[2]s.Seed(context.Background(), service, *n); err != nil {
		logrus.Fatalf("seed: %%v", err)
	}
	logrus.Infof("seeded %%d %[2]s records", *n)
}
`, module, pkg, databaseDir(database), dbOpenArgs(database))
}
