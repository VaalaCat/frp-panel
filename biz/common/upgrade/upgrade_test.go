package upgrade

import "testing"

// launchctlServiceTarget 决定 kickstart 的 domain-target:root(euid 0)= system 守护,
// 非 root = 该用户的 gui/<uid> agent。frpp 以 root 安装,所以生产路径走 system/frpp。
func TestLaunchctlServiceTarget(t *testing.T) {
	cases := []struct {
		name string
		svc  string
		euid int
		uid  int
		want string
	}{
		{name: "root -> system 域(frpp 真实场景)", svc: "frpp", euid: 0, uid: 0, want: "system/frpp"},
		{name: "非 root -> gui/<uid> 域", svc: "frpp", euid: 501, uid: 501, want: "gui/501/frpp"},
		{name: "服务名两侧空白被 trim", svc: "  frpp  ", euid: 0, uid: 0, want: "system/frpp"},
		{name: "root 判定看 euid 而非 uid(sudo 提权)", svc: "frpp", euid: 0, uid: 501, want: "system/frpp"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := launchctlServiceTarget(tc.svc, tc.euid, tc.uid); got != tc.want {
				t.Fatalf("launchctlServiceTarget(%q, euid=%d, uid=%d) = %q, want %q",
					tc.svc, tc.euid, tc.uid, got, tc.want)
			}
		})
	}
}
