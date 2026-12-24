package configs_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/microships/go-msdk/configs"
)

func ExampleLoad() {
	app, err := configs.Load("../examples/users", "local")
	if err != nil {
		panic(err)
	}
	store, ok := app.Exit.Get("userStore")
	if !ok {
		panic("missing userStore")
	}
	path, _ := store.Adapter.Params.Text("path")
	fmt.Println(store.Contract, store.Adapter.Name, path)
	// Output: UserStore sqlite users.db
}

func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, dir := range []string{"config", "variables"} {
		if err := os.CopyFS(filepath.Join(root, ".mship", dir), os.DirFS("../examples/users/.mship/"+dir)); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile("../examples/users/.mship/mship.toml")
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "mship.toml", string(data))
	return root
}
func write(t *testing.T, root, file, data string) {
	t.Helper()
	path := filepath.Join(root, ".mship", file)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestSnapshot(t *testing.T) {
	root := fixture(t)
	t.Setenv("MSA_ENV", "stage")
	stage, err := configs.Load(root, "")
	if err != nil {
		t.Fatal(err)
	}
	store, ok := stage.Exit.Get("userStore")
	if !ok || store.Adapter.Name != "memory" {
		t.Fatal("selector")
	}
	app, err := configs.Load(root, "local")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	exits, err := configs.LoadPorts(configs.Exit, "local")
	if err != nil || exits.Len() != 1 {
		t.Fatal(err)
	}
	if _, err := configs.LoadPorts("core", "local"); err == nil {
		t.Fatal("core zone")
	}
	entry, ok := app.Entry.Get("readUser")
	if !ok || entry.Zone != configs.Entry || entry.Contract != "ReadUser" {
		t.Fatal("wrong entry")
	}
	if _, ok := app.Entry.Get("userStore"); ok {
		t.Fatal("zone collision")
	}
	if v, _ := app.Variable("PAGE_SIZE"); v != "20" {
		t.Fatal("wrong setting")
	}
	write(t, root, "config/exit/plugs/local.toml", "")
	if _, err := configs.Load(root, "local"); err == nil {
		t.Fatal("missing plug accepted")
	}
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			port, _ := app.Exit.Get("userStore")
			path, _ := port.Adapter.Params.Text("path")
			if path != "users.db" || port.Adapter.Name != "sqlite" {
				t.Error("snapshot changed")
			}
		})
	}
	wg.Wait()
}

func TestPolicy(t *testing.T) {
	root := fixture(t)
	t.Setenv("USERS_HOST", "$UNCHANGED")
	t.Setenv("USERS_PASSWORD", "fake-process-only")
	write(t, root, "secrets/production.env", "USERS_PASSWORD=fake-file-only")
	if _, err := configs.Load(root, "production"); err == nil {
		t.Fatal("no authorization")
	}
	allow := func(r configs.Reference) bool {
		if r.Name != "users" || r.Version != "1.0.0" || r.Env != "production" || r.Zone != configs.Exit || r.Port != "userStore" || r.Adapter != "mysql" {
			return false
		}
		return (r.Param == "host" && r.Variable == "USERS_HOST" && !r.Secret) || (r.Param == "password" && r.Variable == "USERS_PASSWORD" && r.Secret)
	}
	app, err := configs.LoadWithPolicy(root, "production", allow)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := app.Exit.Get("userStore")
	params := port.Adapter.Params
	host, _ := params.Text("host")
	password, _ := params.Text("password")
	number, _ := params.Integer("port")
	tls, _ := params.Boolean("tls")
	timeout, _ := params.Float("timeout")
	if host != "$UNCHANGED" || password != "fake-process-only" || number != 3306 || !tls || timeout != 2.5 {
		t.Fatal("wrong resolved inputs")
	}
	if _, ok := params.Text("port"); ok {
		t.Fatal("coerced integer")
	}
	if strings.Contains(fmt.Sprintf("%+v %#v %v", app, port, params), "fake-process") {
		t.Fatal("leak")
	}
	t.Setenv("USERS_PASSWORD", "")
	if _, err := configs.LoadWithPolicy(root, "production", allow); err == nil {
		t.Fatal("empty process value used file")
	}
	if err := os.Unsetenv("USERS_PASSWORD"); err != nil {
		t.Fatal(err)
	}
	app, err = configs.LoadWithPolicy(root, "production", allow)
	if err != nil {
		t.Fatal(err)
	}
	port, _ = app.Exit.Get("userStore")
	if v, _ := port.Adapter.Params.Text("password"); v != "fake-file-only" {
		t.Fatal("missing file fallback")
	}
}

func TestEscapedDollarAndSharedKey(t *testing.T) {
	root := fixture(t)
	write(t, root, "config/exit/ports.toml", "[readUser]\ncontract='UserStore'\noperations=['read']")
	write(t, root, "config/exit/plugs/local.toml", "[readUser]\nadapter='sqlite'\npath='$$price'")
	app, err := configs.Load(root, "local")
	if err != nil {
		t.Fatal(err)
	}
	exit, _ := app.Exit.Get("readUser")
	entry, _ := app.Entry.Get("readUser")
	if v, _ := exit.Adapter.Params.Text("path"); v != "$price" || entry.Contract == exit.Contract {
		t.Fatal("bad identity or escape")
	}
}

func TestInvalid(t *testing.T) {
	const plug = "config/exit/plugs/local.toml"
	const prefix = "[userStore]\nadapter='sqlite'\n"
	for i, tc := range [][2]string{
		{plug, prefix + "path=1"}, {plug, prefix + "path='$BAD-x'"}, {plug, prefix + "path='ok'\nextra=true"},
		{plug, prefix + "path='x'\npath='fake-sensitive'"}, {plug, prefix + "path='x'\n[unknown]"},
		{plug, "[userStore]\nadapter='httpServer'"},
		{"config/entry/ports.toml", "[readUser]\ncontract='ReadUser'\ntransport='grpc'"},
		{"config/exit/ports.toml", "[userStore]\ncontract='UserStore'\noperations=['read','read']"},
		{"config/exit/adapters.toml", "[sqlite]\nimplements=['Other']"},
		{"variables/local.env", "MSA_ENV=stage"}, {"variables/local.env", "A=x\nA=fake-sensitive"},
		{"mship.toml", "name='x'\nversion='1'\nmsa='0.3.0'\nformat=2"},
		{"configs/ports.toml", ""},
		{plug, "[userStore]\nadapter='mysql'\nhost='x'\nport=1\ntls=true\ntimeout=1.0\npassword='fake-sensitive'"},
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			root := fixture(t)
			write(t, root, tc[0], tc[1])
			if _, err := configs.LoadWithPolicy(root, "local", func(configs.Reference) bool { return true }); err == nil || strings.Contains(err.Error(), "fake-sensitive") {
				t.Fatal("expected sanitized error")
			}
		})
	}
	if _, err := configs.Load("../examples/users", "prod"); err == nil {
		t.Fatal("invalid environment")
	}
}

func TestEmptyZoneAndManifestDefault(t *testing.T) {
	root := fixture(t)
	t.Setenv("MSA_ENV", "")
	write(t, root, "mship.toml", "name='users'\nversion='1'\nmsa='0.4.0'\nformat=3\nenv='stage'")
	for _, file := range []string{"ports.toml", "adapters.toml", "plugs/stage.toml"} {
		write(t, root, "config/exit/"+file, "")
	}
	app, err := configs.Load(root, "")
	if err != nil || app.Env != "stage" || app.Exit.Len() != 0 || app.Entry.Len() != 1 {
		t.Fatal("empty exit or manifest default", err)
	}
}

func TestRejectPublicAndPrivateUseOfOneReference(t *testing.T) {
	root := fixture(t)
	write(t, root, "config/exit/plugs/production.toml", "[userStore]\nadapter='mysql'\nhost='$MSDK_DUAL'\nport=1\ntls=true\ntimeout=1.0\npassword='$MSDK_DUAL'")
	_, err := configs.LoadWithPolicy(root, "production", func(configs.Reference) bool { return true })
	if err == nil || !strings.Contains(err.Error(), "mixed public") {
		t.Fatal("expected mixed reference error")
	}
}
