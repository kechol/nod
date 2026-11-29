package shell

import "testing"

var keyCases = []struct{ cmd, want string }{
	// Commands outside the table use their base name.
	{"ls -la", "ls"},
	{"/bin/rm -rf build", "rm"},
	{"python3 -c 'print(1)'", "python3"},
	// git: depth 1, depth 2 for some subcommands, value flags skipped.
	{"git push -u origin feat", "git push"},
	{"git -C ../x push", "git push"},
	{"git -c core.pager=cat log --oneline", "git log"},
	{"git --git-dir=.git status", "git status"},
	{"git --git-dir .git --work-tree . status", "git status"},
	{"git --no-pager diff", "git diff"},
	{"git remote add origin x", "git remote add"},
	{"git stash pop", "git stash pop"},
	{"git submodule update --init", "git submodule update"},
	{"git worktree add ../wt", "git worktree add"},
	{"git config --global user.name x", "git config user.name"},
	{"git bisect start", "git bisect start"},
	{"git config --get user.email", "git config user.email"},
	{"git remote -v", "git remote"},
	{"git config --file x.cfg core.x 1", "git config core.x"},
	{"git stash", "git stash"},
	{"git", "git"},
	{"git -- push", "git"},
	{"git $sub", "git"},
	// gh: depth 2, depth 1 for api.
	{"gh pr create --title x", "gh pr create"},
	{"gh -R o/r issue list", "gh issue list"},
	{"gh api repos/o/r/pulls", "gh api"},
	{"gh api -X POST /x", "gh api"},
	{"gh auth", "gh auth"},
	// docker: depth 1, depth 2 for some groups.
	{"docker ps -a", "docker ps"},
	{"docker --context prod ps", "docker ps"},
	{"docker compose up -d", "docker compose up"},
	{"docker compose -f dev.yml up", "docker compose up"},
	{"docker image rm -f x", "docker image rm"},
	{"docker container ls", "docker container ls"},
	{"docker volume prune", "docker volume prune"},
	{"docker network create n", "docker network create"},
	{"docker system prune -af", "docker system prune"},
	{"docker run --rm alpine", "docker run"},
	// kubectl: depth 1, depth 2 for rollout and config.
	{"kubectl get pods", "kubectl get"},
	{"kubectl -n prod get pods", "kubectl get"},
	{"kubectl --context=prod delete pod x", "kubectl delete"},
	{"kubectl rollout restart deploy/x", "kubectl rollout restart"},
	{"kubectl config use-context dev", "kubectl config use-context"},
	// gcloud: depth 3, or as many words as there are.
	{"gcloud compute instances list", "gcloud compute instances list"},
	{"gcloud --project p compute instances list --zone z", "gcloud compute instances list"},
	{"gcloud auth login", "gcloud auth login"},
	{"gcloud version", "gcloud version"},
	{"gcloud", "gcloud"},
	// aws: depth 2.
	{"aws s3 cp a s3://b/", "aws s3 cp"},
	{"aws --profile dev sts get-caller-identity", "aws sts get-caller-identity"},
	{"aws --region=us-east-1 ec2 describe-instances", "aws ec2 describe-instances"},
	// terraform: depth 1.
	{"terraform plan -out x", "terraform plan"},
	{"terraform -chdir=infra apply", "terraform apply"},
	// npm / pnpm / yarn / bun: depth 1, run excludes the script name.
	{"npm run build", "npm run"},
	{"npm --prefix web install", "npm install"},
	{"pnpm -C web run dev", "pnpm run"},
	{"pnpm --filter api test", "pnpm test"},
	{"yarn add react", "yarn add"},
	{"yarn --cwd web build", "yarn build"},
	{"bun run dev", "bun run"},
	{"bun install", "bun install"},
	// go / cargo / make / mise / brew: depth 1.
	{"go test ./...", "go test"},
	{"go -C sub build", "go build"},
	{"cargo build --release", "cargo build"},
	{"cargo -Z unstable-options build", "cargo build"},
	{"make test", "make test"},
	{"make -C sub -j 4 test", "make test"},
	{"make -j4 all", "make all"},
	{"make DEBUG=1 test", "make test"},
	{"make", "make"},
	{"mise install", "mise install"},
	{"mise -C proj run lint", "mise run"},
	{"brew install jq", "brew install"},
	// An unknown flag before the subcommand ends the key with the flag.
	{"npm --userconfig install publish", "npm --userconfig"},
	{"git --exec-path=/x push", "git push"},
	{"git -X push status", "git -X"},
	{"gh pr --weird create", "gh pr --weird"},
	{"kubectl --unknown prod delete pod x", "kubectl --unknown"},
	{"docker --debug ps", "docker ps"},
	{"make -C sub --jobs 4 test", "make test"},
	{"terraform -chdir infra plan", "terraform plan"},
	{"go -Cfoo build", "go build"},
	{"npm --registry=https://example.com publish", "npm publish"},
	{"npm install --registry x", "npm install"},
	{"git --help", "git"},
}

func TestKeys(t *testing.T) {
	for _, c := range keyCases {
		t.Run(c.cmd, func(t *testing.T) {
			units, err := Parse(c.cmd, "/w")
			if err != nil {
				t.Fatal(err)
			}
			if len(units) != 1 || units[0].Key != c.want {
				t.Fatalf("key of %q = %q, want %q", c.cmd, summaries(units), c.want)
			}
		})
	}
}

func TestBuiltinTableCoversSpec(t *testing.T) {
	spec := map[string]int{"git": 1, "gh": 2, "docker": 1, "kubectl": 1, "gcloud": 3, "aws": 2, "terraform": 1,
		"npm": 1, "pnpm": 1, "yarn": 1, "bun": 1, "go": 1, "cargo": 1, "make": 1, "mise": 1, "brew": 1}
	table := BuiltinKeys()
	for name, depth := range spec {
		if table[name].Depth != depth {
			t.Errorf("%s depth = %d, want %d", name, table[name].Depth, depth)
		}
		tested := false
		for _, c := range keyCases {
			if len(c.cmd) > len(name) && c.cmd[:len(name)+1] == name+" " || c.cmd == name {
				tested = true
			}
		}
		if !tested {
			t.Errorf("no key test for %s", name)
		}
	}
}

func TestKeyOverrides(t *testing.T) {
	p := &Parser{Keys: BuiltinKeys().With(map[string]KeySpec{
		"mytool": {Depth: 2, ValueFlags: []string{"--profile"}},
		"git":    {Depth: 2},
	})}
	cases := map[string]string{
		"mytool --profile dev deploy app --now": "mytool deploy app",
		"mytool":                                "mytool",
		"mytool -v deploy app":                  "mytool -v",
		"git remote add origin x":               "git remote add",
		"git push origin main":                  "git push origin",
		"git -C x push":                         "git -C",
		"gh pr create":                          "gh pr create",
	}
	for cmd, want := range cases {
		units, err := p.Parse(cmd, "/w")
		if err != nil {
			t.Fatal(err)
		}
		if units[0].Key != want {
			t.Errorf("key of %q = %q, want %q", cmd, units[0].Key, want)
		}
	}
	if BuiltinKeys()["git"].Depth != 1 {
		t.Fatal("With modified the builtin table")
	}
}

func TestKeyDirect(t *testing.T) {
	tbl := BuiltinKeys()
	if got := tbl.Key(nil, nil); got != "" {
		t.Fatalf("Key(nil) = %q", got)
	}
	if got := tbl.Key([]string{"git", "$x", "push"}, []bool{false, true, false}); got != "git" {
		t.Fatalf("dynamic subcommand gave %q", got)
	}
}
