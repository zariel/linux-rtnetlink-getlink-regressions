// SPDX-License-Identifier: GPL-2.0
package main

import (
	"context"
	"encoding/xml"
	"strings"
	"testing"
	"time"
)

func TestDomainInterface(t *testing.T) {
	tests := []struct {
		name, vhost    string
		queues, rx, tx int
		driver         *nicDriver
		cpus           int
	}{
		{name: "default", vhost: "default", cpus: 2},
		{name: "vhost", vhost: "on", driver: &nicDriver{Name: "vhost"}, cpus: 2},
		{name: "QEMU", vhost: "off", queues: 4, driver: &nicDriver{Name: "qemu", Queues: 4}, cpus: 4},
		{name: "default backend with queues", vhost: "default", queues: 3, rx: 512, tx: 256,
			driver: &nicDriver{Queues: 3, RX: 512, TX: 256}, cpus: 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := options{profile: "mini", nic: "virtio-non-transitional", mem: 1024, vhost: tt.vhost,
				queues: tt.queues, rx: tt.rx, tx: tt.tx, leaseTimeout: 4 * time.Second}
			spec := domainSpec{Kernel: "/inputs/vmlinuz", Initrd: "/inputs/initrd", Network: "getlink-foo", MAC: "52:54:00:12:34:56"}
			doc, iface, err := domainXML(o, spec)
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				Driver *nicDriver `xml:"devices>interface>driver"`
				Loader *string    `xml:"os>loader"`
				Kernel string     `xml:"os>kernel"`
				CPUs   int        `xml:"vcpu"`
			}
			if err := xml.Unmarshal([]byte(doc), &got); err != nil {
				t.Fatal(err)
			}
			if got.Loader != nil || got.Kernel != spec.Kernel || got.CPUs != tt.cpus {
				t.Errorf("unexpected direct-kernel OS/CPU configuration: %s", doc)
			}
			if got.Driver == nil || tt.driver == nil {
				if got.Driver != tt.driver {
					t.Errorf("unexpected driver presence: %s", iface)
				}
			} else {
				got.Driver.XMLName = xml.Name{}
				if *got.Driver != *tt.driver {
					t.Errorf("driver = %+v, want %+v", got.Driver, tt.driver)
				}
			}
		})
	}
}

func TestCleanupRejectsForeignIdentity(t *testing.T) {
	id := "20261126T181541Z-3a2a46a56675"
	for _, name := range []string{"production", "getlink-abandoned", prefix + id, prefix + id + "-1/other", prefix + id + "-0"} {
		t.Run(name, func(t *testing.T) {
			d := domainIdentity{Name: name, UUID: "c8d5243d-ae2d-4a40-9990-75fadeb26793"}
			if err := cleanupDomain(context.Background(), id, d); err == nil || !strings.Contains(err.Error(), "refusing to clean") {
				t.Fatalf("cleanup(%q) = %v, want refusal before virsh", name, err)
			}
		})
	}

	if !ownDomain(id, prefix+id+"-12") {
		t.Fatal("valid run-owned domain was rejected")
	}
}
