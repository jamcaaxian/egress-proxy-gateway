package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/db"
)

func (s *Service) AddNode(ctx context.Context, node *db.Node, actor string) error {
	if err := normalizeNode(node); err != nil {
		return err
	}
	err := s.apply(ctx, nil, func(tx *db.Store) error {
		if _, err := tx.GetNodeByName(node.Name); err == nil {
			return errors.New("节点名称已存在")
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		return tx.CreateNode(node)
	})
	if err == nil {
		s.audit.Info(actor, "node_add", "新增节点 "+node.Name)
		signal(s.healthWake)
	}
	return err
}

func (s *Service) UpdateNode(ctx context.Context, id int64, actor string, edit func(*db.Node) error) error {
	var name string
	err := s.apply(ctx, nil, func(tx *db.Store) error {
		node, err := tx.GetNode(id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		old := *node
		if err := edit(node); err != nil {
			return err
		}
		if err := normalizeNode(node); err != nil {
			return err
		}
		if node.Name != old.Name {
			if _, err := tx.GetNodeByName(node.Name); err == nil {
				return errors.New("节点名称已存在")
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		if err := tx.UpdateNode(node); err != nil {
			return err
		}
		name = node.Name
		if !sameEndpoint(node, &old) || NodeEnabled(node) && !NodeEnabled(&old) {
			return tx.UpdateNodeHealth(node.ID, db.NodeProbing, 0, "", 0)
		}
		return nil
	})
	if err == nil {
		s.audit.Info(actor, "node_update", "更新节点 "+name)
		signal(s.healthWake)
	}
	return err
}

func (s *Service) DeleteNode(ctx context.Context, id int64, actor string) error {
	err := s.apply(ctx, nil, func(tx *db.Store) error {
		if _, err := tx.GetNode(id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		return tx.DeleteNode(id)
	})
	if err == nil {
		s.audit.Info(actor, "node_delete", fmt.Sprintf("删除节点 #%d", id))
	}
	return err
}

func (s *Service) SaveRule(ctx context.Context, text, actor string) error {
	err := s.apply(ctx, nil, func(tx *db.Store) error { return tx.SaveRule(text, actor) })
	if err == nil {
		s.audit.Info(actor, "rule_save", "规则已保存并生效")
	}
	return err
}
