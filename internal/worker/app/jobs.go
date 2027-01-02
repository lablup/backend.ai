package app

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/ldap"
	"github.com/lablup/backend.ai/internal/authplugin/oauth2"
	"github.com/lablup/backend.ai/internal/authplugin/oidc"
	"github.com/lablup/backend.ai/internal/authplugin/webhook"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/notificationdispatch"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/reconcile"
	ldapclientservice "github.com/lablup/backend.ai/internal/service/ldapclient"
	notificationservice "github.com/lablup/backend.ai/internal/service/notification"
	workerfairshare "github.com/lablup/backend.ai/internal/store/worker/fairshare"
	workeridentityrecheck "github.com/lablup/backend.ai/internal/store/worker/identityrecheck"
	workernotification "github.com/lablup/backend.ai/internal/store/worker/notification"
	workerretention "github.com/lablup/backend.ai/internal/store/worker/retention"
	workerrevisioncontent "github.com/lablup/backend.ai/internal/store/worker/revisioncontent"
	workerrevisionports "github.com/lablup/backend.ai/internal/store/worker/revisionports"
	workervolumeusage "github.com/lablup/backend.ai/internal/store/worker/volumeusage"
	identityrecheckjob "github.com/lablup/backend.ai/internal/worker/identityrecheck"
	fairsharemachine "github.com/lablup/backend.ai/internal/worker/machines/fairshare"
	notificationjob "github.com/lablup/backend.ai/internal/worker/notification"
	revisioncontentjob "github.com/lablup/backend.ai/internal/worker/periodic/revisioncontent"
	retentionjob "github.com/lablup/backend.ai/internal/worker/retention"
	revisionportsjob "github.com/lablup/backend.ai/internal/worker/revisionports"
	volumeusagejob "github.com/lablup/backend.ai/internal/worker/volumeusage"
)

// jobDeps are the shared objects and the options the periodic jobs are built from.
type jobDeps struct {
	pool         *pgxpool.Pool
	secrets      *secret.Pool
	retention    retentionjob.Options
	notification notificationjob.Options
	// revisionPorts tunes the fill of the ports of the revisions.
	revisionPorts revisionportsjob.Options
	// revisionContent tunes the completion of the revisions.
	revisionContent revisioncontentjob.Options
	// modelFiles reads the model definition files; nil when no Storage Proxy is configured.
	modelFiles revisionportsjob.Files
	// volumeUsage tunes the computation of the usage of the volumes.
	volumeUsage volumeusagejob.Options
	// usageProxy computes the usage of the volumes; nil when no Storage Proxy is configured.
	usageProxy volumeusagejob.Proxy
	// identityRecheck tunes the recheck of the external identities.
	identityRecheck identityrecheckjob.Options
	fairShare       fairShareOptions
}

// fairShareOptions tune the observation and the calculation of the fair share.
type fairShareOptions struct {
	observe, calculate fairsharemachine.Options
}

// registerJobs registers on w the periodic jobs that have no Machine. Each runs on the server
// that holds the lease of its name.
func registerJobs(w *reconcile.Worker, d jobDeps) error {
	clock := reconcile.SystemClock{}
	retentionStore, err := workerretention.New(d.pool)
	if err != nil {
		return err
	}
	retention, err := retentionjob.New(retentionStore, d.retention, clock)
	if err != nil {
		return err
	}
	if err := w.RegisterRoutine(retentionjob.Name, retention); err != nil {
		return err
	}
	notificationStore, err := workernotification.New(d.pool, d.secrets)
	if err != nil {
		return err
	}
	notification, err := notificationjob.New(notificationjob.Deps{
		Store: notificationStore, Sender: notificationservice.NewRouter(notificationservice.NewWebhook(nil), notificationservice.NewEmail(notificationservice.EmailOptions{})), Renderer: notificationdispatch.NewRenderer(), Clock: clock,
	}, d.notification)
	if err != nil {
		return err
	}
	if err := w.RegisterRoutine(notificationjob.Name, notification); err != nil {
		return err
	}
	if err := registerRevisionPorts(w, d, clock); err != nil {
		return err
	}
	if err := registerRevisionContent(w, d, clock); err != nil {
		return err
	}
	if err := registerVolumeUsage(w, d, clock); err != nil {
		return err
	}
	if err := registerFairShare(w, d, clock); err != nil {
		return err
	}
	return registerIdentityRecheck(w, d, clock)
}

// registerRevisionPorts registers the fill of the ports of the model revisions that have none.
func registerRevisionPorts(w *reconcile.Worker, d jobDeps, clock reconcile.Clock) error {
	store, err := workerrevisionports.New(d.pool)
	if err != nil {
		return err
	}
	job, err := revisionportsjob.New(store, d.modelFiles, d.revisionPorts, clock)
	if err != nil {
		return err
	}
	return w.RegisterRoutine(revisionportsjob.Name, job)
}

// registerRevisionContent registers the completion of the content of the revisions.
func registerRevisionContent(w *reconcile.Worker, d jobDeps, clock reconcile.Clock) error {
	store, err := workerrevisioncontent.New(d.pool)
	if err != nil {
		return err
	}
	job, err := revisioncontentjob.New(store, d.revisionContent, clock)
	if err != nil {
		return err
	}
	return w.RegisterRoutine(revisioncontentjob.Name, job)
}

// registerVolumeUsage registers the computation of the usage of the volumes under the lease of the
// vfolder, when a Storage Proxy is configured.
func registerVolumeUsage(w *reconcile.Worker, d jobDeps, clock reconcile.Clock) error {
	if d.usageProxy == nil {
		return nil
	}
	store, err := workervolumeusage.New(d.pool)
	if err != nil {
		return err
	}
	job, err := volumeusagejob.New(store, d.usageProxy, d.volumeUsage, clock)
	if err != nil {
		return err
	}
	return w.RegisterTypeRoutine(entity.VFolderKind{}.Type(), job)
}

// registerFairShare registers the observation of the usage of the kernels and the calculation of
// the fair shares.
func registerFairShare(w *reconcile.Worker, d jobDeps, clock reconcile.Clock) error {
	store, err := workerfairshare.New(d.pool)
	if err != nil {
		return err
	}
	observer, err := fairsharemachine.NewObserver(store, clock, d.fairShare.observe)
	if err != nil {
		return err
	}
	if err := w.RegisterRoutine(fairsharemachine.ObserveName, observer); err != nil {
		return err
	}
	calculator, err := fairsharemachine.NewCalculator(store, clock, d.fairShare.calculate)
	if err != nil {
		return err
	}
	return w.RegisterRoutine(fairsharemachine.CalculateName, calculator)
}

// registerIdentityRecheck registers the recheck of the external identities. It configures the
// login methods that rechecks as the API server does, with the kinds of the plugins it rechecks.
func registerIdentityRecheck(w *reconcile.Worker, d jobDeps, clock reconcile.Clock) error {
	store, err := workeridentityrecheck.New(d.pool, d.secrets)
	if err != nil {
		return err
	}
	kinds, err := recheckKinds()
	if err != nil {
		return err
	}
	job, err := identityrecheckjob.New(identityrecheckjob.Deps{Store: store, Registry: kinds, Env: newAuthPluginEnv(), Clock: clock}, d.identityRecheck)
	if err != nil {
		return err
	}
	return w.RegisterRoutine(identityrecheckjob.Name, job)
}

// recheckKinds is the registry of the kinds the recheck configures: the same plugins as the API
// server registers for the login, so an instance is configured the same way in both.
func recheckKinds() (*authplugin.Registry, error) {
	kinds := authplugin.NewRegistry()
	for _, p := range []authplugin.Provider{
		ldap.Provider{Directory: ldapclientservice.New()}, webhook.Provider{}, oidc.Provider{}, oauth2.Provider{},
	} {
		if err := authplugin.Register(kinds, p); err != nil {
			return nil, err
		}
	}
	return kinds, nil
}
