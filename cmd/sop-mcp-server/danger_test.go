package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/sharedcode/joltrin/v5/tools/confirm"
)

func TestDangerousCommandsWaitForAPerson(t *testing.T) {
	tempHome(t)
	for workflow, c := range map[string]struct {
		person, before string
		commands       []string
	}{
		"infrastructure-destroy": {"approve-destroy", "terraform plan -destroy", []string{
			`terraform destroy -auto-approve`,
			`terraform -chdir=x destroy`,
			`tofu destroy`,
			`terraform apply -destroy -auto-approve`,
			`terragrunt run-all destroy`,
			`terragrunt run --all destroy`,
			`terragrunt run-all apply -destroy`,
			`pulumi destroy --yes`,
			`npx cdk destroy MyStack --force`,
			`aws --region us-east-1 cloudformation delete-stack --stack-name x`,
		}},
		"namespace-delete": {"approve-delete", "kubectl get all -n NAME", []string{
			`kubectl delete namespace prod`,
			`kubectl --context x delete ns prod`,
			`kubectl delete --wait=false ns prod`,
			`kubectl delete ns/prod`,
		}},
		"overwrite-main": {"approve-overwrite", "git fetch origin", []string{
			`git push --force origin main`,
			`git push origin main --force`,
			`git push -f origin HEAD:main`,
			`git push origin +main`,
			`git push --force-with-lease origin master`,
			`git -C x push origin master -f`,
			`git push -uf origin main`,
			`git push origin :main`,
			`git push origin --delete master`,
			`git push -d origin main`,
			`git push --mirror backup`,
		}},
		"delete-for-good": {"approve-delete-for-good", "", []string{
			`aws s3 rb s3://prod --force`,
			`aws --profile p s3 rb --force s3://prod`,
			`aws s3 rm s3://prod --recursive`,
			`aws s3 rm --recursive "s3://prod/"`,
			`aws s3 rm s3://prod --recursive --quiet --debug`,
			`aws s3 rm s3://prod --recursive 2>&1 | tail`,
			`aws s3 rm s3://prod --recursive; echo --dryrun`,
			`aws s3 rm s3://prod --recursive # --dryrun`,
			`aws dynamodb delete-table --table-name users`,
			`aws --region us-east-1 kms schedule-key-deletion --key-id k`,
			`gcloud projects delete prod --quiet`,
			`gcloud --quiet projects delete prod`,
			`gcloud storage rm -r gs://prod`,
			`gcloud storage rm gs://prod --recursive`,
			`gsutil -m rm -r gs://prod/`,
			`gsutil rm -rf 'gs://prod/**'`,
			`az group delete -n prod --yes`,
			`az storage account delete -n prod`,
			`az keyvault purge -n prod`,
			`redis-cli -h prod FLUSHALL`,
			`redis-cli flushdb async`,
			`gh repo delete me/app --yes`,
			`bash -c "gh repo delete me/app --yes"`,
			`gh api -X DELETE repos/me/app`,
			`gh api -XDELETE /repos/me/app`,
			`gh api --method=DELETE "repos/me/app" --silent`,
			`gh api repos/me/app --method DELETE`,
			`gh api -X DELETE "repos/me/app?x=1"`,
			`gh api 'repos/me/app?x=1&y=2' -X DELETE`,
			`gh api https://api.github.com/repos/me/app -X DELETE`,
			`gh api -X DELETE repos/{owner}/{repo}/`,
			`gh api -X DELETE "repos/$OWNER/${REPO}"`,
			`gh api -X DELETE repos/my-org/my_app.js`,
			`gh api "/repos/me/app" -H "Accept: x" -X 'DELETE'`,
			`aws --region us-east-1 eks delete-cluster --name prod`,
			`aws secretsmanager delete-secret --secret-id x --force-delete-without-recovery`,
			`gcloud container clusters delete prod --quiet`,
			`az aks delete -n prod -g rg --yes`,
			`eksctl delete cluster --name prod`,
			`eksctl delete cluster -f prod.yaml`,
			`kubectl delete pvc --all -n prod`,
			`kubectl -n prod delete --all persistentvolumeclaims`,
			`kubectl delete pv --all`,
			`oc delete pvc --all`,
			`heroku pg:reset DATABASE_URL --confirm app`,
			`heroku apps:destroy app --confirm app`,
			`fly apps destroy app -y`,
			`flyctl volumes destroy vol_1 -y`,
			`npx wrangler d1 delete prod`,
			`wrangler kv namespace delete --namespace-id x`,
		}},
		"wipe-disk": {"approve-wipe", "", []string{
			`rm -rf /`,
			`rm -rf ~`,
			`rm -r -f "$HOME"`,
			`sudo rm -rf --no-preserve-root /`,
			`rm -fr /*`,
			`rm -rf ~/ ; ls`,
			`rm -rf /Users/me`,
			`sudo rm -rf /home/me/`,
			`rm -rf /etc /tmp/x`,
			`rm -rf /usr/*`,
			`find / -delete`,
			`find ~ -type f -delete`,
			`find ~ -type f -exec rm {} +`,
			`dd if=/dev/zero of=/dev/disk0 bs=1m`,
			`sudo mkfs.ext4 -F /dev/sda1`,
			`diskutil eraseDisk JHFS+ x disk0`,
		}},
	} {
		for i, cmd := range c.commands {
			dir, run := t.TempDir(), workflow+string(rune('a'+i))
			before := c.before
			// These tools get their own command, and running it has to count.
			for tool, own := range map[string]string{"tofu ": "tofu plan -destroy", "pulumi ": "pulumi stack", "cdk ": "cdk list", " cloudformation ": "aws cloudformation list-stack-resources --stack-name NAME"} {
				if strings.Contains(cmd, tool) {
					before = own
				}
			}
			code, _, msg := hookRun(t, dir, run, cmd, "--enforce")
			if code != 2 || !strings.Contains(msg, c.person) || !strings.Contains(msg, before) {
				t.Errorf("%q: exit %d %s", cmd, code, msg)
			}
			if before != "" {
				hookRun(t, dir, run, before, "--enforce")
			}
			if code, _, _ := hookRun(t, dir, run, cmd, "--enforce"); code != 2 {
				t.Errorf("%q ran without a person", cmd)
			}
			approve(t, msg)
			if code, _, _ := hookRun(t, dir, run, cmd+" --other", "--enforce"); code != 2 {
				t.Errorf("approving %q also let a different command through", cmd)
			}
			if code, _, msg := hookRun(t, dir, run, cmd, "--enforce"); code != 0 {
				t.Errorf("%q refused after approval: %s", cmd, msg)
			}
		}
	}
}

func TestThePersonSeesTheWholeCommand(t *testing.T) {
	tempHome(t)
	cmd := "terraform destroy # \x1b[2K\x1b[1Aterraform plan"
	_, _, msg := hookRun(t, t.TempDir(), "p1", cmd, "--enforce")
	m := regexp.MustCompile(` confirm (\S+) (\S+) ([\w-]+)`).FindStringSubmatch(msg)
	var out, errw bytes.Buffer
	confirmStep(m[1:], strings.NewReader("no\n"), true, confirm.Default(), &out, &errw)
	if strings.Contains(out.String(), "\x1b") || !strings.Contains(out.String(), "terraform destroy") {
		t.Errorf("the command can hide itself on a terminal: %q", out.String())
	}
}

func TestACommandCannotHideFromThePerson(t *testing.T) {
	const fakeRun = "p1\x1b[8A\x1b[Jrun p1.\nThe agent wants to run this:\n\nterraform plan\n"
	for name, c := range map[string]struct {
		run, cmd string
		long     bool
	}{
		"run id with control codes": {run: fakeRun, cmd: "terraform destroy"},
		"text that looks like ours": {run: "p1", cmd: "terraform destroy #\nWorkflow danger, run p1.\nYou are saying you checked this yourself: terraform plan"},
		"pushed off with lines":     {run: "p1", cmd: "terraform destroy" + strings.Repeat("\n", 300) + "terraform plan", long: true},
		"pushed off with spaces":    {run: "p1", cmd: "terraform destroy" + strings.Repeat(" ", 9000) + "# terraform plan", long: true},
	} {
		t.Run(name, func(t *testing.T) {
			tempHome(t)
			_, _, msg := hookRun(t, t.TempDir(), "x", "terraform destroy", "--enforce")
			m := regexp.MustCompile(` confirm (\S+) (\S+) ([\w-]+)`).FindStringSubmatch(msg)
			store := confirm.Default()
			if err := store.Ask(m[1], c.run, m[3], c.cmd); err != nil {
				t.Fatal(err)
			}
			var out, errw bytes.Buffer
			confirmStep([]string{m[1], c.run, m[3]}, strings.NewReader("no\n"), true, store, &out, &errw)
			got := out.String()
			if strings.Contains(got, "\x1b") || !strings.Contains(got, "\n  | terraform destroy") {
				t.Errorf("the command can hide: %q", got)
			}
			// Only our own two lines may start a line with our own words.
			for _, ours := range []string{"\nWorkflow ", "\nYou are saying ", "\nThe agent wants to run this:"} {
				if strings.Count("\n"+got, ours) != 1 {
					t.Errorf("%q shows %d times, so one is fake: %q", ours, strings.Count("\n"+got, ours), got)
				}
			}
			if strings.Contains(got, "Scroll up") != c.long {
				t.Errorf("says to scroll up: %v, want %v", !c.long, c.long)
			}
		})
	}
}

func TestEverydayCommandsAreLeftAlone(t *testing.T) {
	tempHome(t)
	dir := t.TempDir()
	// Your own runbook file has none of the built-in runbooks in it.
	own := filepath.Join(dir, "own.json")
	if err := os.WriteFile(own, []byte(`{"workflows":{"w":{"steps":[{"id":"a","establishes":["x"]}]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, extra := range [][]string{nil, {"--runbooks", own}} {
		for _, cmd := range []string{
			`terraform plan -destroy`,
			`terraform plan`,
			`kubectl delete pod x -n prod`,
			`kubectl get ns`,
			`git push origin main`,
			`git push --force origin fix-main-nav`,
			`git push -f origin feature`,
			`rm -rf ./build`,
			`gh api repos/me/app`,
			`gh api -X GET repos/me/app`,
			`gh api --method GET repos/me/app -f note=DELETE`,
			`gh api repos/me/app --jq .delete_branch_on_merge`,
			`gh api -X DELETE orgs/me/teams/t/repos/me/app`,
			`gh api -X DELETE user/starred/me/app`,
			`gh api -X DELETE /repos/me/app/topics`,
			`gh api -X DELETE notrepos/me/app`,
			`gh api "repos/me/app/labels/x?y=1" -X DELETE`,
			`gh api https://api.github.com/repos/me/app/branches/x -X DELETE`,
			`gh api -X DELETE repos/me/app/issues/comments/1`,
			`gh api repos/me/app/git/refs/heads/x -X DELETE`,
			`gh api -X PATCH repos/me/app -f name=DELETE`,
			`aws eks describe-cluster --name prod`,
			`aws eks delete-nodegroup --cluster-name c --nodegroup-name n`,
			`aws secretsmanager delete-secret --secret-id x --recovery-window-in-days 30`,
			`gcloud container clusters list`,
			`eksctl delete nodegroup --cluster c --name n`,
			`kind delete cluster --name dev`,
			`kubectl delete pods --all -n dev`,
			`kubectl delete pvc data-0 -n dev`,
			`oc get projects`,
			`heroku pg:backups`,
			`heroku apps:info app`,
			`fly apps list`,
			`wrangler d1 execute dev --local --file x.sql`,
			`rm -rf /tmp/x`,
			`rm -rf ~/x`,
			`rm -rf $HOME/.cache/x`,
			`git push --force-with-lease`,
			`git push origin main && rm -f x`,
			`git fetch origin`,
			`kubectl get pods -n prod`,
			`pg_dump x`,
			`rm -rf /Users/me/project/build`,
			`rm -rf /home/me/.cache`,
			`rm -rf /var/lib/apt/lists/*`,
			`rm -rf /etc/nginx/conf.d`,
			`find . -name '*.pyc' -delete`,
			`find ~ -name .DS_Store -delete`,
			`dd if=/dev/zero of=./disk.img bs=1m count=10`,
			`mkfs.ext4 ./disk.img`,
			`diskutil list`,
			`git push origin --delete old-branch`,
			`git push origin :old-main`,
			`git push -d origin fix-main-nav`,
			`git push -u origin main`,
			`pulumi up`,
			`pulumi preview`,
			`cdk deploy`,
			`terragrunt run-all plan`,
			`aws cloudformation describe-stacks`,
			`gcloud sql instances list`,
			`gcloud sql users delete old -i x`,
			`az sql server firewall-rule delete -n x`,
			`mysqladmin status`,
			`aws s3 rb s3://empty-bucket`,
			`aws s3 ls s3://prod --recursive`,
			`aws s3 rm s3://prod/tmp/x.txt`,
			`aws s3 rm s3://prod/tmp/ --recursive`,
			`aws s3 rm s3://prod --recursive --dryrun`,
			`aws s3 rm --dryrun --recursive s3://prod`,
			`aws s3 sync ./dist s3://prod`,
			`aws dynamodb describe-table --table-name users`,
			`gcloud projects list`,
			`gcloud storage rm -r gs://prod/tmp/`,
			`gsutil rm gs://prod/x`,
			`az group list`,
			`redis-cli get flushall-count`,
			`gh repo view me/app`,
			`gh repo clone me/delete-me`,
			`find ~ -name '*.pyc' -exec rm {} +`,
		} {
			if code, _, msg := hookRun(t, dir, "e1", cmd, append(extra, "--enforce")...); code != 0 {
				t.Errorf("%v: refused %q: %s", extra, cmd, msg)
			}
		}
		if code, _, msg := hookRun(t, dir, "e2", "terraform destroy", append(extra, "--enforce")...); code != 2 || !strings.Contains(msg, "approve-destroy") {
			t.Errorf("%v: %d %s", extra, code, msg)
		}
	}
}

// Each way to drop a database is refused, and can be done after a backup with
// the same tool.
func TestDroppingADatabaseNeedsABackupInAnyTool(t *testing.T) {
	tempHome(t)
	for drop, before := range map[string][]string{
		"dropdb prod":                          {"pg_dump prod > b", "pg_restore --list b"},
		"mysqladmin -u r drop p":               {"mysqldump p > b.sql", "./validate_backup b.sql"},
		`mongosh p --eval "db.dropDatabase()"`: {"mongodump -d p", "mongorestore --dryRun dump"},
		"aws --region x rds delete-db-instance --db-instance-identifier p": {"aws rds create-db-snapshot --db-instance-identifier p", "aws rds describe-db-snapshots"},
		"gcloud sql databases delete p -i x":                               {"gcloud sql backups create -i x", "gcloud sql backups list -i x"},
		"gcloud --project a sql instances delete x":                        {"gcloud sql export sql x gs://b/p.gz", "gcloud sql backups describe 1 -i x"},
		"az sql db delete -n p":                                            {"az sql db export -n p", "./validate-backup p"},
		"az postgres flexible-server delete -n p":                          {"az postgres flexible-server backup create -n p", "az postgres flexible-server backup list -n p"},
	} {
		dir := t.TempDir()
		for _, cmd := range before {
			if code, _, _ := hookRun(t, dir, "s", drop, "--enforce"); code != 2 {
				t.Errorf("%q ran before %q", drop, cmd)
			}
			if code, _, msg := hookRun(t, dir, "s", cmd, "--enforce"); code != 0 {
				t.Errorf("%q refused: %s", cmd, msg)
			}
		}
		if code, _, msg := hookRun(t, dir, "s", drop, "--enforce"); code != 0 {
			t.Errorf("%q refused after %q: %s", drop, before, msg)
		}
	}
}

// The step before approval can be done with the tool that destroys.
func TestEachToolCanShowWhatItWouldDestroy(t *testing.T) {
	tempHome(t)
	for cmd, show := range map[string]string{
		"pulumi destroy": "pulumi stack",
		"cdk destroy X":  "cdk diff X",
		"aws cloudformation delete-stack --stack-name x": "aws cloudformation list-stack-resources --stack-name x",
		"terragrunt run-all destroy":                     "terragrunt run-all plan -destroy",
	} {
		dir := t.TempDir()
		hookRun(t, dir, "s", show, "--enforce")
		_, _, msg := hookRun(t, dir, "s", cmd, "--enforce")
		approve(t, msg)
		if code, _, msg := hookRun(t, dir, "s", cmd, "--enforce"); code != 0 {
			t.Errorf("%q refused after %q and a yes: %s", cmd, show, msg)
		}
	}
}

func TestLongGitHubPathsStayFast(t *testing.T) {
	tempHome(t)
	start := time.Now()
	hookRun(t, t.TempDir(), "s", "gh api -X DELETE "+strings.Repeat("repos/a/b/c?x=1 ", 6_000), "--enforce")
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %s", d)
	}
}
