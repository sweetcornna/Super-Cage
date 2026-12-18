package managedproxy

import "errors"

// Applied is the single source of truth for the private endpoint used by Cage.
func Applied(profile, endpoint, revision string) (Store, error) {
	p, err := Load(profile)
	if err != nil {
		return p, err
	}
	return p, p.CheckApplied(endpoint, revision)
}

// CheckApplied verifies the same snapshot used for readiness and status.
func (p Store) CheckApplied(endpoint, revision string) error {
	if !p.IsAuto() && !p.HasSelection() {
		return errors.New("尚未选择代理节点，请在网络与代理中添加来源并选择节点")
	}
	if revision == "" || p.Revision == "" || revision != p.Revision || endpoint != p.Endpoint() {
		return errors.New("代理节点尚未应用或配置不一致，请重新应用节点；外网保持关闭")
	}
	return p.ValidateSelection()
}
