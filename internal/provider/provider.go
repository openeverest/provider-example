// Package provider implements an OpenEverest provider that runs memcached
// directly on Kubernetes, with no operator in between.
//
// Real providers translate an Instance into a custom resource owned by a
// database operator. This one translates it into a StatefulSet and a headless
// Service, which keeps every OpenEverest concept visible without the reader
// having to learn an operator's API first.
//
// The four methods below are the whole contract. Each delegates to its own
// file so the lifecycle stays readable:
//
//	Validate → validate.go  reject specs this provider cannot serve
//	Sync     → sync.go      make the cluster match the spec
//	Status   → status.go    report what the cluster actually looks like
//	Cleanup  → this file    tear down anything not garbage collected
package provider

import (
	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/openeverest/openeverest/v2/provider-runtime/controller"

	"github.com/openeverest/provider-example/internal/common"
)

// Compile-time check that Provider implements the required interface.
var _ controller.ProviderInterface = (*Provider)(nil)

// Provider implements controller.ProviderInterface for memcached.
type Provider struct {
	controller.BaseProvider

	opts Options
}

// Options describe the cluster the provider runs on.
type Options struct {
	// OpenShift leaves pod UIDs and GIDs to the restricted-v2 SCC, which
	// rejects fixed IDs outside the namespace's range. See DetectOpenShift.
	OpenShift bool
}

// New creates a new Provider.
func New(opts Options) *Provider {
	return &Provider{
		opts: opts,
		BaseProvider: controller.BaseProvider{
			ProviderName: common.ProviderName,
			// The runtime's scheme already knows the OpenEverest APIs and
			// core/v1; anything else a provider touches must be registered
			// here, including apps/v1.
			SchemeFuncs: []func(*runtime.Scheme) error{
				appsv1.AddToScheme,
			},
			// Without this watch the Instance would only be reconciled on its
			// own changes, so Status() would never notice pods becoming ready.
			WatchConfigs: []controller.WatchConfig{
				controller.WatchOwned(&appsv1.StatefulSet{}),
			},
		},
	}
}

// Validate rejects Instance specs this provider cannot serve. The admission
// webhook calls it when an Instance is written, and the runtime again before
// every Sync, reporting its errors on the Instance's Ready condition. It gets
// no Context, so it cannot read the cluster.
func (p *Provider) Validate(in controller.ValidationInput) controller.ValidationResult {
	return validate(in)
}

// Sync makes the cluster match the Instance spec. It runs on every
// reconciliation and must be idempotent.
func (p *Provider) Sync(c *controller.Context) error {
	return sync(c, p.opts)
}

// Status reports facts about the workload: whether it runs the current spec,
// whether clients can connect, and what is wrong. The runtime derives the
// Instance's phase and conditions from them.
func (p *Provider) Status(c *controller.Context) (controller.Status, error) {
	return status(c)
}

// Cleanup runs when an Instance is deleted, before the runtime drops its
// finalizer.
//
// There is nothing to do here: every object this provider creates goes through
// Context.Apply, which sets a controller reference back to the Instance, so
// Kubernetes garbage collects them. Implement this method when a provider
// creates something outside the Instance's ownership graph — a cluster-scoped
// object, or a resource in another namespace — or when teardown has to be
// waited on, in which case return controller.WaitFor to be reconciled again.
func (p *Provider) Cleanup(_ *controller.Context) error {
	return nil
}
