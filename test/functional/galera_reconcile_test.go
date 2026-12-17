/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package functional_test

import (
	. "github.com/onsi/ginkgo/v2" //revive:disable:dot-imports
	. "github.com/onsi/gomega"    //revive:disable:dot-imports

	"github.com/google/uuid"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	mariadb_ctrl "github.com/openstack-k8s-operators/mariadb-operator/internal/controller"
	mariadb "github.com/openstack-k8s-operators/mariadb-operator/internal/mariadb"
)

// reconcileGalera drives the GaleraReconciler directly against envtest.
// Reconcile errors after the services are created (e.g. a missing input
// secret blocks a later stage) are expected and ignored: this spec is
// about the resources reconciled with Server-Side Apply.
func reconcileGalera(name types.NamespacedName) {
	kclient, err := kubernetes.NewForConfig(cfg)
	Expect(err).NotTo(HaveOccurred())
	r := &mariadb_ctrl.GaleraReconciler{
		Client:    k8sClient,
		APIReader: k8sClient,
		Kclient:   kclient,
		Scheme:    scheme.Scheme,
	}
	//nolint:errcheck
	_, _ = r.Reconcile(ctx, ctrl.Request{NamespacedName: name})
}

var _ = Describe("Galera reconcile with Server-Side Apply", func() {
	var namespace string

	BeforeEach(func() {
		namespace = uuid.New().String()
		th.CreateNamespace(namespace)
		DeferCleanup(th.DeleteNamespace, namespace)
	})

	It("creates the database services and does not churn on re-reconcile", func() {
		galera := CreateGaleraConfig(namespace, GetDefaultGaleraSpec())
		name := types.NamespacedName{Namespace: namespace, Name: galera.GetName()}
		headlessName := types.NamespacedName{Namespace: namespace, Name: mariadb.ResourceName(galera.GetName())}

		// The first reconcile adds the finalizer, subsequent passes
		// create the RBAC resources and the services.
		Eventually(func(g Gomega) {
			reconcileGalera(name)
			for _, key := range []types.NamespacedName{name, headlessName} {
				svc := &corev1.Service{}
				g.Expect(k8sClient.Get(ctx, key, svc)).To(Succeed())
			}
		}, timeout, interval).Should(Succeed())

		svc := &corev1.Service{}
		Expect(k8sClient.Get(ctx, name, svc)).To(Succeed())
		Expect(svc.Spec.Ports[0].TargetPort.IntValue()).To(Equal(3306))
		Expect(svc.Spec.SessionAffinity).To(Equal(corev1.ServiceAffinityNone))
		Expect(svc.Spec.Selector[mariadb.ActivePodSelectorKey]).To(Equal(galera.GetName() + "-galera-0"))
		// The service fields are owned by our Server-Side Apply field
		// manager.
		managedByOperator := false
		for _, mf := range svc.GetManagedFields() {
			if mf.Manager == mariadb.FieldManager && mf.Operation == metav1.ManagedFieldsOperationApply {
				managedByOperator = true
			}
		}
		Expect(managedByOperator).To(BeTrue())
		svcResourceVersion := svc.ResourceVersion
		headless := &corev1.Service{}
		Expect(k8sClient.Get(ctx, headlessName, headless)).To(Succeed())
		headlessResourceVersion := headless.ResourceVersion

		// Re-reconciling with the identical under-specified desired
		// state must not produce a write: the resourceVersions of both
		// services stay unchanged, i.e. no spurious reconcile noise.
		for range 3 {
			reconcileGalera(name)
		}
		svc = &corev1.Service{}
		Expect(k8sClient.Get(ctx, name, svc)).To(Succeed())
		Expect(svc.ResourceVersion).To(Equal(svcResourceVersion))
		Expect(svc.Spec.Ports[0].TargetPort.IntValue()).To(Equal(3306))
		headless = &corev1.Service{}
		Expect(k8sClient.Get(ctx, headlessName, headless)).To(Succeed())
		Expect(headless.ResourceVersion).To(Equal(headlessResourceVersion))

		// Simulate the script running inside the galera containers: it
		// switches the active pod the service routes to. The next
		// reconcile must not revert it.
		Expect(k8sClient.Get(ctx, name, svc)).To(Succeed())
		svc.Spec.Selector[mariadb.ActivePodSelectorKey] = galera.GetName() + "-galera-1"
		Expect(k8sClient.Update(ctx, svc)).To(Succeed())

		reconcileGalera(name)

		svc = &corev1.Service{}
		Expect(k8sClient.Get(ctx, name, svc)).To(Succeed())
		Expect(svc.Spec.Selector[mariadb.ActivePodSelectorKey]).To(Equal(galera.GetName() + "-galera-1"))
	})
})
