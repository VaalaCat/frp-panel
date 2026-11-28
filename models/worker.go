package models

import (
	"fmt"
	"sort"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/utils"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/samber/lo"
	"gorm.io/gorm"
)

type WorkerModel struct {
	CreatedAt time.Time
	UpdatedAt time.Time
	DeletedAt gorm.DeletedAt `gorm:"index"`
}

type Worker struct {
	*WorkerModel
	*WorkerEntity
	Agents  []Agent `gorm:"many2many:worker_agents;constraint:OnUpdate:CASCADE,OnDelete:RESTRICT;"`
	Version int64   `gorm:"not null;default:0"`
}

type WorkerEntity struct {
	ID             string `gorm:"type:varchar(255);uniqueIndex;not null;primaryKey"`
	Name           string `gorm:"type:varchar(255);index"`
	UserId         uint32 `gorm:"index"`
	TenantId       uint32 `gorm:"index"`
	Socket         JSON[*pb.Socket]
	CodeEntry      string
	Code           string
	ConfigTemplate string
}

func (w *Worker) TableName() string {
	return "workers"
}

func (w *WorkerEntity) FromPB(worker *pb.Worker) *WorkerEntity {
	w.ID = worker.GetWorkerId()
	w.Name = worker.GetName()
	w.UserId = uint32(worker.GetUserId())
	w.TenantId = uint32(worker.GetTenantId())
	w.Socket = JSON[*pb.Socket]{Data: worker.GetSocket()}
	w.CodeEntry = worker.GetCodeEntry()
	w.Code = worker.GetCode()
	w.ConfigTemplate = worker.GetConfigTemplate()

	return w
}

func (w *WorkerEntity) ToPB() *pb.Worker {
	return &pb.Worker{
		WorkerId:       lo.ToPtr(w.ID),
		Name:           lo.ToPtr(w.Name),
		UserId:         lo.ToPtr(uint32(w.UserId)),
		TenantId:       lo.ToPtr(uint32(w.TenantId)),
		Socket:         w.Socket.Data,
		CodeEntry:      lo.ToPtr(w.CodeEntry),
		Code:           lo.ToPtr(w.Code),
		ConfigTemplate: lo.ToPtr(w.ConfigTemplate),
	}
}

func (w *Worker) FromPB(worker *pb.Worker) *Worker {
	if w.WorkerEntity == nil {
		w.WorkerEntity = &WorkerEntity{}
	}
	if w.WorkerModel == nil {
		w.WorkerModel = &WorkerModel{}
	}

	w.WorkerEntity = w.WorkerEntity.FromPB(worker)
	w.Version = worker.GetVersion()
	return w
}

func (w *Worker) ToPB() *pb.Worker {
	if w.WorkerEntity == nil {
		w.WorkerEntity = &WorkerEntity{}
	}
	if w.WorkerModel == nil {
		w.WorkerModel = &WorkerModel{}
	}

	ret := w.WorkerEntity.ToPB()
	ret.Version = w.Version
	ret.AgentIds = make([]string, 0, len(w.Agents))
	for _, agent := range w.Agents {
		ret.AgentIds = append(ret.AgentIds, agent.AgentID)
	}
	sort.Strings(ret.AgentIds)
	return ret
}

func HttpIngressLBGroup(workerId string, cfg *v1.HTTPProxyConfig) string {
	return fmt.Sprintf("lb-group-%s-%s", workerId, utils.MD5(fmt.Sprint(cfg.DomainConfig.CustomDomains, cfg.SubDomain)))
}
