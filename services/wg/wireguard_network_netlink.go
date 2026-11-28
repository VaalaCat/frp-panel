//go:build !windows
// +build !windows

package wg

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/vishvananda/netlink"
)

// configureLinkAddress 等待链路出现并配置地址/MTU/up。与 wireGuard 结构解耦,
// embedded(TUN)与 kernel(netlink wireguard link)两种后端共用。
func configureLinkAddress(ifaceName, localAddr string, mtu int, log *logrus.Entry) error {
	log = log.WithField("op", "initNetwork")

	// 等待 TUN 设备在内核中完全注册,避免竞态条件
	var link netlink.Link
	var err error
	maxRetries := 10
	for i := 0; i < maxRetries; i++ {
		link, err = netlink.LinkByName(ifaceName)
		if err == nil {
			break
		}
		if i < maxRetries-1 {
			log.Debugf("attempt %d: waiting for iface '%s' to be ready, will retry...", i+1, ifaceName)
			time.Sleep(100 * time.Millisecond)
		}
	}
	if err != nil {
		return errors.Join(fmt.Errorf("get iface '%s' via netlink after %d retries", ifaceName, maxRetries), err)
	}
	log.Debugf("successfully found interface '%s' via netlink", ifaceName)
	if err := disableInterfaceRedirects(defaultProcRoot, ifaceName); err != nil {
		return err
	}

	addr, err := netlink.ParseAddr(localAddr)
	if err != nil {
		return errors.Join(fmt.Errorf("parse local addr '%s' for netlink", localAddr), err)
	}

	if err = netlink.AddrAdd(link, addr); err != nil && !os.IsExist(err) {
		return errors.Join(fmt.Errorf("add IP '%s' to '%s'", localAddr, ifaceName), err)
	} else if os.IsExist(err) {
		log.Infof("IP %s already on '%s'.", localAddr, ifaceName)
	} else {
		log.Infof("IP %s added to '%s'.", localAddr, ifaceName)
	}

	if err = netlink.LinkSetMTU(link, mtu); err != nil {
		log.Warnf("Set MTU %d on '%s' via netlink: %v. TUN MTU is %d.",
			mtu, ifaceName, err, mtu)
	} else {
		log.Infof("Iface '%s' MTU %d set via netlink.", ifaceName, mtu)
	}

	if err = netlink.LinkSetUp(link); err != nil {
		return errors.Join(fmt.Errorf("bring up iface '%s' via netlink", ifaceName), err)
	}

	log.Infof("Iface '%s' up via netlink.", ifaceName)
	return nil
}

func (w *wireGuard) initNetwork() error {
	return configureLinkAddress(w.ifce.GetInterfaceName(), w.ifce.GetLocalAddress(), int(w.ifce.GetInterfaceMtu()), w.svcLogger)
}

// teardownLink 把指定网卡设为 down。与 wireGuard 结构解耦,
// embedded(TUN)与 kernel(netlink wireguard link)两种后端共用。
func teardownLink(ifaceName string, log *logrus.Entry) {
	log = log.WithField("op", "cleanupNetwork")

	link, err := netlink.LinkByName(ifaceName)
	if err == nil {
		if err := netlink.LinkSetDown(link); err != nil {
			log.Warnf("Failed to LinkSetDown '%s' after wgDevice.Up() error: %v", ifaceName, err)
		}
	}
	log.Debug("Cleanup network complete.")
}

func (w *wireGuard) cleanupNetwork() {
	log := w.svcLogger.WithField("op", "cleanupNetwork")

	if w.useGvisorNet {
		log.Infof("skip network cleanup for gvisor netstack")
		return
	}

	teardownLink(w.ifce.GetInterfaceName(), w.svcLogger)
}
