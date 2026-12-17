package testserver

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sync/errgroup"
	"miren.dev/runtime/api/admin/admin_v1alpha"
	"miren.dev/runtime/api/entityserver"
	"miren.dev/runtime/api/entityserver/entityserver_v1alpha"
	"miren.dev/runtime/api/server/server_v1alpha"
	"miren.dev/runtime/components/coordinate"
	"miren.dev/runtime/components/ipalloc"
	"miren.dev/runtime/components/netresolve"
	"miren.dev/runtime/components/ocireg"
	"miren.dev/runtime/components/runner"
	"miren.dev/runtime/controllers/sandbox"
	"miren.dev/runtime/network"
	"miren.dev/runtime/observability"
	"miren.dev/runtime/pkg/rpc"
	"miren.dev/runtime/pkg/serverinfo"
	"miren.dev/runtime/pkg/slogfmt"
	"miren.dev/runtime/pkg/testutils"
	"miren.dev/runtime/servers/admin"
	"miren.dev/runtime/servers/httpingress"
	serverinfosrv "miren.dev/runtime/servers/serverinfo"
)

// Server is a running TestServer.
type Server struct {
	// Address is the coordinator's RPC address, for rpc.State.Connect.
	Address string
}

// TestServer spins up an equivalent of the dev server for testing purposes.
//
// Every listener gets a free port rather than the dev server's fixed ones (8443,
// 8444, 80, 5000): CI runs test packages in parallel, and two packages that each
// start a TestServer would otherwise race for the same binds (MIR-2245). The OCI
// registry therefore isn't at ocireg.Host, so cluster.local:5000 image
// references don't resolve against it.
func TestServer(t *testing.T) (*Server, error) {
	ctx := t.Context()
	// Create a cancellable context
	ctx, ctxCancel := context.WithCancel(ctx)
	eg, sub := errgroup.WithContext(ctx)

	testDeps, cleanup := testutils.NewTestDeps()
	t.Cleanup(cleanup)

	optsAddress := fmt.Sprintf("localhost:%d", testutils.GetFreePort(t))
	optsRunnerAddress := fmt.Sprintf("localhost:%d", testutils.GetFreePort(t))
	optsRunnerId := "dev"

	log := slog.New(slogfmt.NewTestHandler(t, &slog.HandlerOptions{Level: slog.LevelDebug}))

	res, hm := netresolve.NewLocalResolver()

	tempDir := t.TempDir()

	co := coordinate.NewControlPlane(coordinate.NewFoundation(log, coordinate.CoordinatorConfig{
		Address:       optsAddress,
		EtcdEndpoints: []string{"http://etcd:2379"},
		Prefix:        "/" + testDeps.Namespace,
		Resolver:      res,
		TempDir:       tempDir,
		DataPath:      filepath.Join(tempDir, "coordinator"),
		Mem:           testDeps.Mem,
		Cpu:           testDeps.CPU,
		Logs:          testDeps.Logs,
		NoAuth:        true,
	}))

	t.Log("Starting coordinator")
	err := co.Start(sub)
	if err != nil {
		log.Error("failed to start coordinator", "error", err)
		ctxCancel()
		return nil, err
	}
	// Cleanup runs in reverse registration order. Register the coordinator now
	// so the HTTP and OCI servers below drain before coordinator RPC shuts down.
	t.Cleanup(func() {
		log.Info("Stopping coordinator and controllers")
		ctxCancel()

		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := co.Stop(shutdownCtx); err != nil {
			log.Error("failed to stop coordinator", "error", err)
		}
	})

	// Create subnet from test deps
	subnet := testDeps.Subnet

	// Run the runner!

	// Create RPC client to interact with coordinator
	scfg, err := co.ServiceConfig()
	if err != nil {
		ctxCancel()
		return nil, err
	}

	// Create RPC client to interact with coordinator
	rs, err := scfg.State(ctx, rpc.WithLogger(log))
	if err != nil {
		log.Error("failed to create RPC client", "error", err)
		ctxCancel()
		return nil, err
	}

	client, err := rs.Connect(optsAddress, "entities")
	if err != nil {
		log.Error("failed to connect to RPC server", "error", err)
		ctxCancel()
		return nil, err
	}

	eac := entityserver_v1alpha.NewEntityAccessClient(client)
	ec := entityserver.NewClient(log, eac)

	ipa := ipalloc.NewAllocator(log, testDeps.ServicePrefixes)
	eg.Go(func() error {
		defer t.Log("ipallocator watch complete")
		return ipa.Watch(ctx, eac)
	})

	// Ingress is a data-plane participant even when it shares this process with
	// the control plane.
	instance := serverinfo.New()
	instance.MarkReady()
	hs := httpingress.NewServer(ctx, log, httpingress.IngressConfig{
		RequestTimeout: 60 * time.Second,
		DataPath:       filepath.Join(tempDir, "coordinator"),
		Instance:       instance,
	}, client, co.WorkloadControl().Activator(), testDeps.HTTPMetrics, testDeps.LogWriter)
	adminServer := admin.NewServer(log, ec, hs, testDeps.LogWriter)
	co.Server().ExposeValue("dev.miren.runtime/admin", admin_v1alpha.AdaptAdmin(adminServer))
	co.Server().ExposeValue("dev.miren.runtime/server-info", server_v1alpha.AdaptServerInfo(serverinfosrv.NewServer(instance)))

	rcfg, err := co.RunnerConfig(optsRunnerAddress)
	if err != nil {
		ctxCancel()
		return nil, err
	}

	// Create network service manager
	netServ := network.NewServiceManager(log, eac)

	// Create observability components
	statusMon := observability.NewStatusMonitor(log)
	logsMaintainer := observability.NewLogsMaintainer()

	// Use testDeps.LogWriter (PersistentLogWriter) so logs can be read back via VictoriaLogs
	logWriter := testDeps.LogWriter

	// Create sandbox metrics
	sbMetrics := sandbox.NewMetrics()
	sbMetrics.Log = log
	sbMetrics.CPUUsage = testDeps.CPU
	sbMetrics.MemUsage = testDeps.Mem

	deps := runner.RunnerDeps{
		CC:              testDeps.CC,
		Namespace:       testDeps.Namespace,
		Bridge:          testDeps.Bridge,
		Tempdir:         tempDir,
		Subnet:          subnet,
		NetServ:         netServ,
		LogsMaintainer:  logsMaintainer,
		LogWriter:       logWriter,
		StatusMon:       statusMon,
		IPv4Routable:    testDeps.IPv4Routable,
		ServicePrefixes: testDeps.ServicePrefixes,
		NftTable:        testDeps.NftTable,
		DisableLocalNet: false,
		Resolver:        res,
		SandboxMetrics:  sbMetrics,
		IsCoordinator:   true,
	}

	r, err := runner.NewRunner(log, deps, runner.RunnerConfig{
		Id:            optsRunnerId,
		ListenAddress: optsRunnerAddress,
		Workers:       1,
		Config:        rcfg,
		DataPath:      t.TempDir(),
	})
	if err != nil {
		ctxCancel()
		return nil, err
	}

	err = r.Start(sub, eg)
	if err != nil {
		ctxCancel()
		return nil, err
	}

	httpServer := &http.Server{
		Addr:    fmt.Sprintf(":%d", testutils.GetFreePort(t)),
		Handler: hs,
	}

	// Register cleanup function to shutdown the HTTP server
	t.Cleanup(func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			log.Error("failed to shutdown HTTP ingress server", "error", err)
		}
		log.Info("HTTP ingress server shutdown complete")
	})

	// Use errgroup to capture and propagate HTTP server errors
	eg.Go(func() error {
		log.Info("Starting HTTP ingress server", "addr", httpServer.Addr)
		err := httpServer.ListenAndServe()
		if err == http.ErrServerClosed {
			log.Info("ingress server closed")
			return nil
		}
		if err != nil {
			log.Error("failed to start HTTP server", "error", err)
			return err
		}
		return nil
	})

	// Create OCI registry
	ociRegistry := ocireg.NewRegistry(filepath.Join(tempDir, "oci"), log, ec, nil)

	// Start the OCI Registry
	err = ociRegistry.Start(ctx, fmt.Sprintf(":%d", testutils.GetFreePort(t)))
	if err != nil {
		log.Error("failed to start OCI registry", "error", err)
		ctxCancel()
		return nil, err
	}

	// Register cleanup for OCI registry server
	t.Cleanup(func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := ociRegistry.Shutdown(shutdownCtx); err != nil {
			log.Error("failed to shutdown OCI registry server", "error", err)
		}
		log.Info("OCI registry server shutdown complete")
	})

	regAddr := subnet.Router().Addr()

	log.Info("OCI registry URL", "url", regAddr)

	hm.SetHost("cluster.local", regAddr)

	log.Info("Starting test server", "address", optsAddress, "runner_id", optsRunnerId)

	// Wait in a separate goroutine for any errors from the errgroup
	eg.Go(func() error {
		// This goroutine will exit when the first error occurs in any of the
		// other goroutines in the group, or when the context is canceled
		<-sub.Done()
		if err := sub.Err(); err != nil && err != context.Canceled {
			log.Error("component error detected", "error", err)
			return err
		}
		return nil
	})

	// Let the server run until the test ends or until an error occurs
	return &Server{Address: optsAddress}, nil
}
