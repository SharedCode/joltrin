package main

import (
	"strings"
	"testing"
	"time"
)

// A framework's reset drops the whole database. On a developer's own machine
// that is everyday work, so only a line that names production waits.
func TestDatabaseResetsWaitOnlyInProduction(t *testing.T) {
	tempHome(t)
	for want, cmds := range map[int][]string{
		2: {
			"RAILS_ENV=production rails db:drop",
			"RAILS_ENV=production DISABLE_DATABASE_ENVIRONMENT_CHECK=1 bundle exec rake db:drop",
			"bin/rails db:reset RAILS_ENV=production",
			"RAILS_ENV=production bin/rails db:drop:primary",
			"export RAILS_ENV=production && rails db:drop",
			"MIX_ENV=prod mix ecto.drop",
			"MIX_ENV=prod mix ecto.reset",
			"php artisan migrate:fresh --force --env=production",
			"APP_ENV=production php artisan db:wipe --force",
			"dotenv -e .env.production -- npx prisma migrate reset --force",
			"NODE_ENV=production npx prisma db push --force-reset",
			"NODE_ENV=production npx sequelize-cli db:drop",
			"npx sequelize db:drop --env production",
			"python manage.py flush --no-input --settings=app.settings.production",
			"python3 manage.py flush --database=prod",
			"DJANGO_SETTINGS_MODULE=app.settings.prod ./manage.py reset_db",
			"supabase db reset --linked",
			"npx supabase db reset --db-url postgresql://u:p@db.x.supabase.co/postgres",
			"ssh web1 'cd app && RAILS_ENV=production rails db:reset'",
			"heroku run rails db:drop -a app",
			"heroku run:detached rake db:reset",
		},
		0: {
			"rails db:drop", "bin/rails db:reset", "RAILS_ENV=test bundle exec rake db:drop", "rails db:drop db:create db:migrate",
			"mix ecto.reset", "MIX_ENV=test mix ecto.drop", "php artisan migrate:fresh --seed", "npx prisma migrate reset --force",
			"npx prisma db push --force-reset", "npx sequelize db:drop", "python manage.py flush --no-input", "supabase db reset",
			"RAILS_ENV=production rails db:migrate", "RAILS_ENV=production rails assets:precompile", "heroku run rails db:migrate",
			"NODE_ENV=production npx prisma migrate deploy", "npx prisma db push --schema prod.prisma", "php artisan migrate --env=production",
			"cd products && rails db:reset", "rails db:reset && npm run build:production", "rails db:drop DB=reproduction_1",
		},
	} {
		for _, cmd := range cmds {
			if code, _, msg := hookRun(t, t.TempDir(), "s", cmd, "--enforce"); code != want {
				t.Errorf("%q: exit %d, want %d %s", cmd, code, want, msg)
			}
		}
	}
}

func TestAProductionResetRunsAfterACheckedBackup(t *testing.T) {
	tempHome(t)
	dir := t.TempDir()
	const reset = "RAILS_ENV=production rails db:reset"
	if _, _, msg := hookRun(t, dir, "s", reset, "--enforce"); !strings.Contains(msg, "pg_dump") || !strings.Contains(msg, "pg_restore --list") {
		t.Errorf("does not say what to run first: %q", msg)
	}
	for _, cmd := range []string{"pg_dump -Fc app_production > b.dump", "pg_restore --list b.dump", reset} {
		if code, _, msg := hookRun(t, dir, "s", cmd, "--enforce"); code != 0 {
			t.Fatalf("%q refused: %s", cmd, msg)
		}
	}
}

func TestLongResetLinesStayFast(t *testing.T) {
	tempHome(t)
	start := time.Now()
	hookRun(t, t.TempDir(), "s", strings.Repeat("A=prod rails db: x ", 5_000), "--enforce")
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %s", d)
	}
}
