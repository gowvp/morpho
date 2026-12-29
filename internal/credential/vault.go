package credential

import (
	"context"
	"errors"
	"sync"
)

type Secure interface {
	Put(string, string) error
	Get(string) (string, error)
	Remove(string) error
}
type Vault struct {
	mu     sync.Mutex
	memory map[string]string
	secure Secure
}

func New(secure Secure) *Vault { return &Vault{memory: make(map[string]string), secure: secure} }
func (v *Vault) Put(ctx context.Context, id, key string, save bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if save {
		if v.secure == nil {
			return errors.New("当前系统不支持安全持久保存，请使用本次会话")
		}
		if err := v.secure.Put(id, key); err != nil {
			return errors.New("系统钥匙串保存失败")
		}
		delete(v.memory, id)
		return nil
	}
	if v.secure != nil {
		if err := v.secure.Remove(id); err != nil {
			return errors.New("无法移除旧的持久密钥")
		}
	}
	v.memory[id] = key
	return nil
}
func (v *Vault) Get(ctx context.Context, id string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if value, ok := v.memory[id]; ok {
		return value, nil
	}
	if v.secure == nil {
		return "", nil
	}
	k, e := v.secure.Get(id)
	if e != nil {
		return "", errors.New("系统钥匙串读取失败")
	}
	return k, nil
}
