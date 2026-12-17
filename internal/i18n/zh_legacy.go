package i18n

import (
	"regexp"
	"strings"
)

// Chinese that older versions wrote to disk or stored in settings.
//
// Names on disk keep it, so existing shares, backups and folders are still found.
// The Legacy functions turn stored values into the English they are now.
const (
	DiskPersonal   = "个人"         // personal folders under the system data folder
	DiskPhotos     = "照片"         // photos folder in a personal folder, for those who use Chinese
	DiskVMs        = "虚拟机"        // folder in a storage pool that holds VMs
	DiskQuarantine = ".yesnas-隔离" // quarantine folder of the virus scan
	DiskSysBackup  = "系统配置"       // folder of the system configuration inside backup versions
	DiskWorking    = "备份中"        // start of the folder an unfinished backup is written in, the same in every language
	DiskWorkingOld = "（备份中）"      // end of the task name in that folder, used briefly before it was the same in every language
	SharePersonal  = "我的文件"       // name of the personal share in Samba and WebDAV
	DecoyMark      = "YesNAS 防勒索诱饵文件：用来尽早发现勒索软件，请不要修改、改名或删除。\n"
	OldManaged     = "# 由 YesNAS 管理\n" // first line of config files older versions wrote
	AdminGroup     = "管理员"             // group name sent to apps that sign in with YesNAS, which they match on
	oldSysSource   = "系统配置"
)

// DecoyNames are the decoy files in each shared folder.
var DecoyNames = []string{"!000 请勿修改-YesNAS 防勒索.docx", "~~zz 请勿修改-YesNAS 防勒索.xlsx"}

var (
	oldDaily  = regexp.MustCompile(`^每天 (\d\d:\d\d)$`)
	oldWeekly = regexp.MustCompile(`^每周([日一二三四五六]) (\d\d:\d\d)$`)
	oldDays   = map[string]string{"日": "Sundays", "一": "Mondays", "二": "Tuesdays", "三": "Wednesdays", "四": "Thursdays", "五": "Fridays", "六": "Saturdays"}
	oldUnread = regexp.MustCompile(`^(\d+) 项没有权限读取$`)
	oldKinds  = map[string]string{"增量": "Incremental", "完整": "Full", "镜像": "Mirror"}
)

// LegacySchedule turns a backup schedule stored by an older version into the English form.
func LegacySchedule(s string) string {
	switch {
	case s == "每小时":
		return "Hourly"
	case s == "手动":
		return "Manual"
	}
	if m := oldDaily.FindStringSubmatch(s); m != nil {
		return "Daily at " + m[1]
	}
	if m := oldWeekly.FindStringSubmatch(s); m != nil {
		return oldDays[m[1]] + " at " + m[2]
	}
	return s
}

// LegacySource turns a backup source stored by an older version into the current ID; sys is that ID for the system configuration.
func LegacySource(s, sys string) string {
	if s == oldSysSource {
		return sys
	}
	return s
}

// LegacyBackupNote turns the note of a backup run stored by an older version into English.
func LegacyBackupNote(s string) string {
	if !HasHan(s) {
		return s
	}
	parts := strings.Split(s, "，")
	for i, p := range parts {
		if p == "没有新内容" {
			parts[i] = "No new content"
		} else if m := oldUnread.FindStringSubmatch(p); m != nil {
			parts[i] = m[1] + " unreadable"
		} else if kind, size, ok := strings.Cut(p, " "); ok && oldKinds[kind] != "" {
			parts[i] = oldKinds[kind] + " " + size
		} else {
			parts[i] = Back(p)
		}
	}
	return strings.Join(parts, ", ")
}
