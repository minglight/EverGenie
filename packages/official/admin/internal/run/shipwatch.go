package run

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/minglight/evergenie/sdk"
)

// 上線程式（cmd/evergenie-ship）常駐時每分鐘把心跳寫在 <release_state>/ship/ship-beat.json。它自己死了不會說話，
// 所以由這個家的 admin 程式看：心跳停太久就通知主人。沒有這個檔＝沒裝過，或人停掉它的時候搬走了，不管。
const (
	ShipBeatName = "ship-beat.json"
	shipTold     = "ship-beat-told" // 說過停在哪個時間的心跳了；存檔，家重開後才不會同一次停又說一遍
	shipSilent   = 10 * time.Minute
	shipAgain    = 3 * time.Minute // 看到停住之後隔這麼久再看一次還是停著才說
)

// ShipBeat 是心跳檔的內容。
type ShipBeat struct {
	At   time.Time `json:"at"`
	Mode string    `json:"mode,omitempty"` // 執行中的模式；空＝讀不懂設定檔、停著
}

// NotifyFunc 發一則通知；測試用假的。
type NotifyFunc func(ctx context.Context, req *sdk.NotifySendRequest) error

// watchShip 看心跳。隔一陣子再看還停在同一個時間才說（電腦剛睡醒時心跳本來就是舊的），同一次停只說一次。
func (s *Service) watchShip(ctx context.Context, cfg Config) error {
	if s.Notify == nil {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(cfg.ReleaseState, "ship", ShipBeatName))
	if os.IsNotExist(err) {
		return nil
	}
	var beat ShipBeat
	if err == nil {
		err = json.Unmarshal(data, &beat)
	}
	if err != nil {
		return fmt.Errorf("讀不到上線程式的心跳：%w", err)
	}
	silent := s.Now().Sub(beat.At)
	if silent <= shipSilent && silent >= -shipSilent { // 比現在晚很多＝時鐘往回跳過，那個時間不能當成還活著
		s.beatSeen = time.Time{}
		return nil
	}
	if !s.beatSeen.Equal(beat.At) {
		s.beatSeen, s.beatFrom = beat.At, s.Now()
		return nil
	}
	told, at := filepath.Join(cfg.ReleaseState, "ship", shipTold), beat.At.Format(time.RFC3339Nano)
	if s.beatTold == at || s.Now().Sub(s.beatFrom) < shipAgain {
		return nil
	}
	if last, err := os.ReadFile(told); err == nil && string(last) == at {
		return nil
	}
	err = s.Notify(ctx, &sdk.NotifySendRequest{Agent: actor, Category: sdk.CategoryApprove, Urgent: true, Title: "上線程式沒有在動了",
		Context: fmt.Sprintf("它最後一次有動靜是 %s（那之後過了 %d 分鐘）。這段時間不會自動上線，已經換上去的也沒有人看著、壞了不會自動退回。", beat.At.Local().Format("01-02 15:04"), int(max(silent, 0).Minutes())),
		Todo:    "請秘書照維運手冊「上線程式」看它為什麼停", Options: []string{"知道了"}, By: &sdk.Actor{Name: actor}})
	if err != nil {
		return err
	}
	s.beatTold = at // 存不了檔的話，這支還在的時候至少不重複說
	return os.WriteFile(told, []byte(at), 0o600)
}
