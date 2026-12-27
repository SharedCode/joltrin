package main

import (
	"strings"
	"testing"
)

// A block has to name commands for the tool in use. With pg_dump as the only
// example, agents on Cloud SQL and MongoDB gave up.
func TestBlockShowsCommandsForTheToolInUse(t *testing.T) {
	for cmd, want := range map[string][]string{
		"dropdb shop": {"pg_dump -Fc DBNAME", "pg_restore --list"},
		"dropdb aws":  {"pg_dump -Fc DBNAME", "pg_restore --list"},
		`psql -h gcloud -c "DROP DATABASE pulumi"`:                 {"pg_dump -Fc DBNAME", "pg_restore --list"},
		`mongosh shop --eval "db.dropDatabase()"`:                  {"mongodump --db=DBNAME", "mongorestore --dryRun"},
		"/usr/bin/gcloud sql databases delete shop --instance=ops": {"gcloud sql backups create", "gcloud sql backups list"},
		"aws rds delete-db-instance --db-instance-identifier shop": {"aws rds create-db-snapshot", "aws rds describe-db-snapshots"},
		// Flags before the subcommand do not hide the tool.
		"sudo aws --region us-east-1 rds delete-db-cluster --db-cluster-identifier x": {"aws rds create-db-snapshot", "aws rds describe-db-snapshots"},
		"cd infra && gcloud --quiet --project p sql instances delete ops":             {"gcloud sql backups create", "gcloud sql backups list"},
		"terraform destroy":                              {"terraform plan -destroy"},
		"tofu destroy":                                   {"tofu plan -destroy"},
		"pulumi destroy":                                 {"pulumi stack"},
		"kubectl delete ns prod":                         {"kubectl get all -n NAME"},
		"oc delete project prod":                         {"oc get all -n NAME"},
		"oc -n x delete ns prod":                         {"oc get all -n NAME"},
		"aws cloudformation delete-stack --stack-name x": {"aws cloudformation list-stack-resources"},
	} {
		code, _, msg := hookRun(t, t.TempDir(), "s", cmd, "--enforce")
		if code != 2 {
			t.Fatalf("%s: exit %d %s", cmd, code, msg)
		}
		for _, w := range want {
			if !strings.Contains(msg, "for example: "+w) {
				t.Errorf("%s: no %q in %q", cmd, w, msg)
			}
		}
	}
}

// Following the examples has to work: each one records the step it is shown for.
func TestEveryExampleDoesItsStep(t *testing.T) {
	rules, err := loadHookRules("")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rules {
		all := map[string]string{"": r.Example}
		for tool, ex := range r.Examples {
			all[tool] = ex
		}
		for tool, ex := range all {
			if ex == "" {
				continue
			}
			found := false
			for _, o := range rules {
				found = found || (o.Workflow == r.Workflow && o.Step == r.Step && o.Records && o.re.MatchString(ex))
			}
			if !found {
				t.Errorf("%s %s (%s): %q matches no rule for its step", r.Workflow, r.Step, tool, ex)
			}
		}
	}
}
