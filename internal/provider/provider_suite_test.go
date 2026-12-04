package provider

import (
	"testing"

	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/klog/v2"
)

func TestProvider(t *testing.T) {
	// The SDK's leader election logs through klog; keep the test output clean.
	klog.SetLogger(logr.Discard())
	RegisterFailHandler(Fail)
	RunSpecs(t, "Provider Suite")
}
