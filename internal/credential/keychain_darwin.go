//go:build darwin && cgo

package credential

import (
	"errors"
	"github.com/keybase/go-keychain"
)

const service = "com.ixugo.aigc-studio.provider"

type systemKeychain struct{}

func System() Secure { return systemKeychain{} }
func (sys systemKeychain) Put(id, key string) error {
	item := keychain.NewGenericPassword(service, id, "AIGC Studio", []byte(key), "")
	err := keychain.AddItem(item)
	if errors.Is(err, keychain.ErrorDuplicateItem) {
		query := keychain.NewItem()
		query.SetSecClass(keychain.SecClassGenericPassword)
		query.SetService(service)
		query.SetAccount(id)
		data := keychain.NewItem()
		data.SetData([]byte(key))
		return keychain.UpdateItem(query, data)
	}
	return err
}
func (sys systemKeychain) Get(id string) (string, error) {
	b, e := keychain.GetGenericPassword(service, id, "", "")
	if errors.Is(e, keychain.ErrorItemNotFound) {
		return "", nil
	}
	return string(b), e
}
func (sys systemKeychain) Remove(id string) error {
	e := keychain.DeleteGenericPasswordItem(service, id)
	if errors.Is(e, keychain.ErrorItemNotFound) {
		return nil
	}
	return e
}
