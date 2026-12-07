/*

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

package resources

import (
	"fmt"

	corev1 "k8s.io/api/core/v1"

	pln "github.com/samba-in-kubernetes/samba-operator/internal/planner"
)

const (
	userSecretVolName = "users-config"
	wbSocketsVolName  = "samba-wb-sockets-dir"
	stateVolName      = "samba-state-dir"
	osRunVolName      = "run"
	joinJSONVolName   = "join-data"
	ctdbSocketVolName = "ctdb-sockets"
	ctdbLockVolName   = "ctdb-lock"

	ctdbLegacySocketDir = "/var/run/ctdb"
	ctdbSocketDir       = "/run/samba/ctdb"
	ctdbLockDir         = "/var/lib/samba/lock/ctdb"
)

type volMountTag uint

const (
	// add `tagUnset  = volMountTag(0)` once needed
	tagData   = volMountTag(0x1)
	tagConfig = volMountTag(0x2)
	tagMeta   = volMountTag(0x4)
	tagCTDB   = volMountTag(0x8)

	tagCTDBConfig = tagCTDB | tagConfig
	tagCTDBMeta   = tagCTDB | tagMeta
)

type volMount struct {
	volume corev1.Volume
	mount  corev1.VolumeMount
	tag    volMountTag
}

func getVolumes(vols []volMount) []corev1.Volume {
	v := make([]corev1.Volume, len(vols))
	for i := range vols {
		v[i] = vols[i].volume
	}
	return v
}

func getMounts(vols []volMount) []corev1.VolumeMount {
	m := make([]corev1.VolumeMount, len(vols))
	for i := range vols {
		m[i] = vols[i].mount
	}
	return m
}

type volKeeper struct {
	vols []volMount
}

// newVolKeeper returns an empty volKeeper.
func newVolKeeper() *volKeeper {
	return &volKeeper{vols: []volMount{}}
}

// add a single volMount. Returns the current volKeeper.
func (vk *volKeeper) add(v volMount) *volKeeper {
	vk.vols = append(vk.vols, v)
	return vk
}

// extend the volumes kept. Returns the current volKeeper.
func (vk *volKeeper) extend(vs []volMount) *volKeeper {
	vk.vols = append(vk.vols, vs...)
	return vk
}

// validate the volume/mounts are in a good state, returning an
// error describing the issue or nil on no error.
func (vk *volKeeper) validate() error {
	vnames := map[string]bool{}
	for _, vmnt := range vk.vols {
		if vmnt.volume.Name != vmnt.mount.Name {
			return fmt.Errorf(
				"volume/mount name mismatch: %s != %s",
				vmnt.volume.Name,
				vmnt.mount.Name)
		}
		if vnames[vmnt.volume.Name] {
			return fmt.Errorf(
				"duplicate volume name found: %s",
				vmnt.volume.Name)
		}
		vnames[vmnt.volume.Name] = true
	}
	return nil
}

// mustValidate panics if the volKeeper or the contained volume/mounts
// are in a bad state. See validate for details. Returns the current
// volkeeper for chaining.
func (vk *volKeeper) mustValidate() *volKeeper {
	// call check to validate certain programmer level invariants
	// are good. Ideally, this is exercised by a unit test.
	if err := vk.validate(); err != nil {
		panic(err)
	}
	return vk
}

// all volumes tracked by the volKeeper.
func (vk *volKeeper) all() []volMount {
	return vk.mustValidate().vols
}

// clone an existing volKeeper, returning the new instance.
func (vk *volKeeper) clone() *volKeeper {
	vk2 := &volKeeper{vols: make([]volMount, len(vk.vols))}
	copy(vk2.vols, vk.vols)
	return vk2
}

// exclude volume mounts by returning a new volKeeper with all volMounts that
// match the given tag removed.
func (vk *volKeeper) exclude(t volMountTag) *volKeeper {
	vk2 := &volKeeper{vols: []volMount{}}
	for _, vmnt := range vk.vols {
		if vmnt.tag&t == t {
			continue
		}
		vk2.vols = append(vk2.vols, vmnt)
	}
	return vk2
}

func shareVolumeAndMount(planner *pln.Planner, pvcName string) volMount {
	var vmnt volMount
	// volume
	pvcVolName := pvcName + "-smb"
	vmnt.volume = corev1.Volume{
		Name: pvcVolName,
		VolumeSource: corev1.VolumeSource{
			PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
				ClaimName: pvcName,
			},
		},
	}
	// mount
	vmnt.mount = corev1.VolumeMount{
		MountPath: planner.Paths().ShareMountPath(),
		Name:      pvcVolName,
	}
	vmnt.tag = tagData
	return vmnt
}

func configVolumeAndMount(planner *pln.Planner) volMount {
	var vmnt volMount
	// volume
	cmSrc := &corev1.ConfigMapVolumeSource{}
	cmSrc.Name = planner.InstanceName()
	vmnt.volume = corev1.Volume{
		Name: configMapName,
		VolumeSource: corev1.VolumeSource{
			ConfigMap: cmSrc,
		},
	}
	// mount
	vmnt.mount = corev1.VolumeMount{
		MountPath: planner.Paths().ContainerConfigDir(),
		Name:      configMapName,
	}
	vmnt.tag = tagConfig
	return vmnt
}

func userConfigVolumeAndMount(planner *pln.Planner) volMount {
	var vmnt volMount
	// volume
	uss := planner.UserSecuritySource()
	vmnt.volume = corev1.Volume{
		Name: userSecretVolName,
		VolumeSource: corev1.VolumeSource{
			Secret: &corev1.SecretVolumeSource{
				SecretName: uss.Secret,
				Items: []corev1.KeyToPath{{
					Key:  uss.Key,
					Path: planner.Paths().UsersConfigBaseName(),
				}},
			},
		},
	}
	// mount
	vmnt.mount = corev1.VolumeMount{
		MountPath: planner.Paths().UsersConfigDir(),
		Name:      userSecretVolName,
	}
	vmnt.tag = tagConfig
	return vmnt
}

func sambaStateVolumeAndMount(planner *pln.Planner) volMount {
	var vmnt volMount
	// todo: should this use a persistent volume?
	// volume
	vmnt.volume = corev1.Volume{
		Name: stateVolName,
		VolumeSource: corev1.VolumeSource{
			EmptyDir: &corev1.EmptyDirVolumeSource{
				Medium: corev1.StorageMediumDefault,
			},
		},
	}
	// mount
	vmnt.mount = corev1.VolumeMount{
		MountPath: planner.Paths().SambaStateDir(),
		Name:      stateVolName,
	}
	vmnt.tag = tagMeta
	return vmnt
}

func osRunVolumeAndMount(planner *pln.Planner) volMount {
	var vmnt volMount
	// volume
	vmnt.volume = corev1.Volume{
		Name: osRunVolName,
		VolumeSource: corev1.VolumeSource{
			EmptyDir: &corev1.EmptyDirVolumeSource{
				Medium: corev1.StorageMediumMemory,
			},
		},
	}
	// mount
	vmnt.mount = corev1.VolumeMount{
		MountPath: planner.Paths().OSRunDir(),
		Name:      osRunVolName,
	}
	vmnt.tag = tagMeta
	return vmnt
}

func wbSocketsVolumeAndMount(planner *pln.Planner) volMount {
	var vmnt volMount
	// volume
	vmnt.volume = corev1.Volume{
		Name: wbSocketsVolName,
		VolumeSource: corev1.VolumeSource{
			EmptyDir: &corev1.EmptyDirVolumeSource{
				Medium: corev1.StorageMediumMemory,
			},
		},
	}
	// mount
	vmnt.mount = corev1.VolumeMount{
		MountPath: planner.Paths().WinbindSocketsDir(),
		Name:      wbSocketsVolName,
	}
	vmnt.tag = tagMeta
	return vmnt
}

func joinJSONFileVolumeAndMount(planner *pln.Planner, index int) volMount {
	var vmnt volMount
	// volume
	vname := joinJSONVolumeSuffix(joinJSONVolName, index)
	j := planner.SecurityConfig.Spec.JoinSources[index]
	vmnt.volume = corev1.Volume{
		Name: vname,
		VolumeSource: corev1.VolumeSource{
			Secret: &corev1.SecretVolumeSource{
				SecretName: j.UserJoin.Secret,
				Items: []corev1.KeyToPath{{
					Key:  j.UserJoin.Key,
					Path: planner.Paths().JoinJSONBaseName(),
				}},
			},
		},
	}
	// mount
	vmnt.mount = corev1.VolumeMount{
		MountPath: planner.Paths().JoinJSONSourceDir(index),
		Name:      vname,
	}
	vmnt.tag = tagConfig
	return vmnt
}

func svcWatchVolumeAndMount(dir string) volMount {
	var vmnt volMount
	// volume
	name := "svcwatch"
	vmnt.volume = corev1.Volume{
		Name: name,
		VolumeSource: corev1.VolumeSource{
			EmptyDir: &corev1.EmptyDirVolumeSource{
				Medium: corev1.StorageMediumMemory,
			},
		},
	}
	// mount
	vmnt.mount = corev1.VolumeMount{
		MountPath: dir,
		Name:      name,
	}
	vmnt.tag = tagMeta
	return vmnt
}

func ctdbConfigVolumeAndMount(_ *pln.Planner) volMount {
	var vmnt volMount
	name := "ctdb-config"
	vmnt.volume = corev1.Volume{
		Name: name,
		VolumeSource: corev1.VolumeSource{
			EmptyDir: &corev1.EmptyDirVolumeSource{
				Medium: corev1.StorageMediumMemory,
			},
		},
	}
	vmnt.mount = corev1.VolumeMount{
		MountPath: "/etc/ctdb",
		Name:      name,
	}
	vmnt.tag = tagCTDBConfig
	return vmnt
}

func ctdbPersistentVolumeAndMount(_ *pln.Planner) volMount {
	var vmnt volMount
	// this was an empty dir in my hand-rolled example yaml file
	// but now I'm looking at this and wondering. Keeping it the same
	// for now, but look here first if something seems askance.
	name := "ctdb-persistent"
	vmnt.volume = corev1.Volume{
		Name: name,
		VolumeSource: corev1.VolumeSource{
			EmptyDir: &corev1.EmptyDirVolumeSource{
				Medium: corev1.StorageMediumMemory,
			},
		},
	}
	vmnt.mount = corev1.VolumeMount{
		MountPath: "/var/lib/ctdb/persistent",
		Name:      name,
	}
	vmnt.tag = tagCTDBMeta
	return vmnt
}

func ctdbVolatileVolumeAndMount(_ *pln.Planner) volMount {
	var vmnt volMount
	name := "ctdb-volatile"
	vmnt.volume = corev1.Volume{
		Name: name,
		VolumeSource: corev1.VolumeSource{
			EmptyDir: &corev1.EmptyDirVolumeSource{
				Medium: corev1.StorageMediumMemory,
			},
		},
	}
	vmnt.mount = corev1.VolumeMount{
		MountPath: "/var/lib/ctdb/volatile",
		Name:      name,
	}
	vmnt.tag = tagCTDBMeta
	return vmnt
}

func ctdbSocketsVolumeAndMount(_ *pln.Planner) volMount {
	var vmnt volMount
	vmnt.volume = corev1.Volume{
		Name: ctdbSocketVolName,
		VolumeSource: corev1.VolumeSource{
			EmptyDir: &corev1.EmptyDirVolumeSource{
				Medium: corev1.StorageMediumMemory,
			},
		},
	}
	// mount
	vmnt.mount = corev1.VolumeMount{
		MountPath: ctdbLegacySocketDir,
		Name:      ctdbSocketVolName,
	}
	vmnt.tag = tagCTDBMeta
	return vmnt
}

// ensureCTDBRuntimeMounts also applies to existing StatefulSet pod templates.
func ensureCTDBRuntimeMounts(spec *corev1.PodSpec) bool {
	var daemon *corev1.Container
	changed := false
	// Share the socket volume at both paths for pre-4.25 and newer images.
	for i := range spec.Containers {
		container := &spec.Containers[i]
		if !hasVolumeMountName(container, ctdbSocketVolName) {
			continue
		}
		if addMountIfMissing(container, ctdbSocketVolName, ctdbSocketDir) {
			changed = true
		}
		if container.Name == "ctdb" {
			daemon = container
		}
	}

	// Only the daemon needs the TCP listener lock directory.
	if daemon == nil || !addMountIfMissing(daemon, ctdbLockVolName, ctdbLockDir) {
		return changed
	}
	if !hasVolumeName(spec.Volumes, ctdbLockVolName) {
		spec.Volumes = append(spec.Volumes, corev1.Volume{
			Name: ctdbLockVolName,
			VolumeSource: corev1.VolumeSource{
				EmptyDir: &corev1.EmptyDirVolumeSource{},
			},
		})
	}
	return true
}

func hasVolumeMountName(container *corev1.Container, volumeName string) bool {
	for _, mount := range container.VolumeMounts {
		if mount.Name == volumeName {
			return true
		}
	}
	return false
}

func hasVolumeName(volumes []corev1.Volume, volumeName string) bool {
	for i := range volumes {
		if volumes[i].Name == volumeName {
			return true
		}
	}
	return false
}

func hasMountPath(container *corev1.Container, mountPath string) bool {
	for _, mount := range container.VolumeMounts {
		if mount.MountPath == mountPath {
			return true
		}
	}
	return false
}

func addMountIfMissing(container *corev1.Container, name, path string) bool {
	if hasMountPath(container, path) {
		return false
	}
	container.VolumeMounts = append(container.VolumeMounts, corev1.VolumeMount{
		Name:      name,
		MountPath: path,
	})
	return true
}

func ctdbSharedStateVolumeAndMount(
	_ *pln.Planner, pvcName string) volMount {
	// ---
	var vmnt volMount
	// we've discussed the possibility of doing without this rwx pvc to
	// bridge the shared state of the ctdb enabled pods, but for now we
	// have not tried any alternatives. so here it is.
	pvcVolName := pvcName + "-ctdb"
	vmnt.volume = corev1.Volume{
		Name: pvcVolName,
		VolumeSource: corev1.VolumeSource{
			PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
				ClaimName: pvcName,
			},
		},
	}
	// mount
	vmnt.mount = corev1.VolumeMount{
		MountPath: "/var/lib/ctdb/shared",
		Name:      pvcVolName,
	}
	vmnt.tag = tagCTDBMeta
	return vmnt
}

func joinJSONVolumeSuffix(v string, index int) string {
	return fmt.Sprintf("%s-%d", v, index)
}
