package i18n

// Chinese for messages assembled from pieces, added after the switch to English source.
func init() {
	m := map[string]string{
		"The saved system is used from the next restart":                        "重启后使用之前保存的系统",
		"Erased the old saved system":                                           "已删除之前保存的旧系统",
		"Starting from the saved system. Restarting":                            "使用之前保存的系统，正在重启",
		"Runs from memory after the next restart":                               "下次重启后从内存运行",
		"Runs from the USB stick after the next restart":                        "下次重启后从 U 盘运行",
		"Only the USB system can change how it runs":                            "只有 U 盘系统可以更改运行方式",
		"Made drive %s the boot drive":                                          "已把硬盘 %s 做成启动盘",
		"Made drive %s the boot drive. Restart, then unplug the USB stick":      "已把硬盘 %s 做成启动盘，重启后拔掉 U 盘",
		"Installed the system on drive %s. Restart, then unplug the USB stick":  "已把系统安装到硬盘 %s，重启后拔掉 U 盘",
		"Couldn't install to the internal drive: %s":                            "安装到内置硬盘失败：%s",
		"The system isn't saved on a pool yet":                                  "系统还没有保存到存储池",
		"Already installing":                                                    "正在安装",
		"This saved system wasn't found":                                        "没有找到这个保存的系统",
		"%s found errors in its last scrub. See Storage pools for details.":     "%s 上次检查发现错误，去存储池看详情。",
		"An old array or LVM on the drive is still in use: %s":                  "硬盘上的旧阵列或 LVM 还在使用：%s",
		"The drive may still be in use. Stop the containers using it first: %s": "硬盘可能还在使用，请先停止用到它的容器：%s",
		"couldn't save the system settings: %s":                                 "保存系统设置失败：%s",
		"Created pool %s in the free space of the USB stick":                    "已用 U 盘的剩余空间创建存储池 %s",
		"%s unmounted":                      "%s 已卸载",
		"%s ejected. You can unplug it now": "%s 已弹出，可以拔下了",
		"Removed the hot spare from %s":     "%s 的热备盘已移除",
		"Started checking the data of %s":   "%s 开始校验数据",
		"Speed test couldn't write: %s":     "测速写入失败：%s",
		"Speed test couldn't read: %s":      "测速读取失败：%s",
		"Couldn't unlock: %s":               "解锁失败：%s",
		"Couldn't mount. The file system may not have been shut down cleanly, or it is damaged: %s": "挂载失败，文件系统可能没有正常关闭或已损坏：%s",
		"Unmounted, but couldn't disconnect %s. Wait a few seconds before unplugging: %s":           "已卸载，但没能断开 %s，拔下前请稍等几秒：%s",
		"All users":                                                                                    "所有用户",
		"The admin user name must be %s":                                                               "管理员的用户名要用 %s",
		"No writable boot drive found":                                                                 "找不到能写入的启动盘",
		"Couldn't make the boot drive writable: %s":                                                    "启动盘改不成可写：%s",
		"Couldn't make the boot drive read-only again: %s":                                             "启动盘改不回只读：%s",
		"Not enough space on the boot drive":                                                           "启动盘空间不够",
		"Couldn't switch back to the program in the image: %s":                                         "换回镜像里的程序失败：%s",
		"This version has no package for this device":                                                  "这个版本没有适合本机的安装包",
		"The package doesn't match the update information":                                             "安装包和更新信息对不上",
		"Development builds don't update online":                                                       "开发版本不在线升级",
		"Couldn't find the running program":                                                            "找不到正在运行的程序",
		"Not running from the system folder, so it doesn't update online":                              "不是从系统目录运行的，不在线升级",
		"The update information has a bad signature and was ignored":                                   "更新信息的签名不对，已忽略",
		"The update information is malformed":                                                          "更新信息格式不对",
		"The update information isn't for YesNAS":                                                      "更新信息不是给 YesNAS 的",
		"Couldn't reach the update server":                                                             "连不上更新服务器",
		"The update server returned an error (%d)":                                                     "更新服务器出错（%d）",
		"The update server returned something unexpected":                                              "更新服务器返回的内容不对",
		"Already on this version or newer":                                                             "已经是这个版本或更新的版本",
		"The package is too large":                                                                     "安装包太大",
		"The new version can't run on this device, so it wasn't installed":                             "新版本在这台设备上运行不了，没有安装",
		"The package is build %d, not build %d as the update information says, so it wasn't installed": "安装包的构建号是 %d，和更新信息的 %d 不一样，没有安装",
		"Couldn't replace the program: %s":                                                             "替换程序失败：%s",
		"Couldn't download the package. Check the network":                                             "下载安装包失败，请检查网络",
		"Couldn't download the package (%d)":                                                           "下载安装包失败（%d）",
		"The download was interrupted. Try again":                                                      "下载安装包时断开了，请重试",
		"The downloaded package failed verification, so it wasn't installed":                           "下载的安装包校验不对，没有安装",
		"The package is malformed":                                                                     "安装包格式不对",
		"The package is incomplete":                                                                    "安装包不完整",
		"The package has no %s":                                                                        "安装包里没有 %s",
		"Suspicious program running: %s":                                                               "可疑程序在运行：%s",
		"%s mount docker.sock, which amounts to root access. Make sure you trust them":                 "%s 挂载了 docker.sock，相当于有 root 权限，确认它们可信",
		"the web page": "网页",
		"A file with the same name is already at the original location":                 "原来的位置已经有同名文件",
		"Couldn't read the snapshot records: %s":                                        "读不到快照记录：%s",
		"%s now gets its address automatically":                                         "%s 改为自动获取地址",
		"%s has no SSH key yet and couldn't sign in after this change. Add a key first": "%s 还没有 SSH 密钥，改完会登不上。先给它加上密钥",
		"YesNAS %s is available":                                                        "YesNAS %s 可以更新",
		"No new version to install. Check for updates first":                            "没有可以安装的新版本，请先检查更新",
		"Update YesNAS":                    "更新 YesNAS",
		"Updated YesNAS to %s. Restarting": "YesNAS 更新到 %s，正在重新启动",
		"It runs from memory; after the computer restarts it goes back to the version on the USB stick": "从内存运行，重启电脑后会回到 U 盘里的版本",
		"The storage holding %s isn't mounted":                                                          "%s 所在的存储没有挂载",
		"New version available. Recreating %s with the same settings":                                   "有新版本，按原配置重建 %s",
		"%s already has other storage mounted":                                                          "%s 已经挂载了别的存储",
		"No domain managed by this key contains %s":                                                     "这个密钥管理的域名里没有 %s",
		"The new version renamed settings: %s":                                                          "新版改了配置名称：%s",
		"Deleted, but some things couldn't be cleaned up: %s":                                           "已经删除，但有些内容没有清理掉：%s",
		"%s failed: %s": "%s 失败：%s",
	}
	// pool operations: on their own, with their object, and as the verb in "turn it off first, then …"
	for _, o := range [][4]string{
		{"Mount pool", "Mount %s", "mount it", "挂载存储池|挂载"},
		{"Unmount pool", "Unmount %s", "unmount it", "卸载存储池|卸载"},
		{"Eject external drive", "Eject %s", "eject it", "弹出移动硬盘|弹出"},
		{"Rename pool", "Rename %s", "rename it", "重命名存储池|重命名"},
		{"Create pool", "Create pool %s", "create it", "创建存储池|创建"},
		{"Format pool", "Format %s", "format it", "格式化存储池|格式化"},
		{"Delete pool", "Delete %s", "delete it", "删除存储池|删除"},
		{"Expand pool", "Expand %s", "expand it", "扩容存储池|扩容"},
		{"Replace drive", "Replace a drive in %s", "replace the drive", "更换硬盘|更换硬盘"},
		{"Set hot spare", "Set a hot spare for %s", "set the hot spare", "设置热备盘|设置热备盘"},
		{"Remove hot spare", "Remove the hot spare from %s", "remove the hot spare", "移除热备盘|移除热备盘"},
		{"Scrub pool", "Scrub pool %s", "scrub it", "校验存储池|校验"},
		{"Test pool speed", "Test speed of %s", "test its speed", "测速存储池|测速"},
		{"Back up key", "Back up the key for %s", "back up the key", "备份密钥|备份密钥"},
		{"Test drive", "Test drive %s", "test it", "检测硬盘|检测"},
		{"Erase drive", "Erase drive %s", "erase it", "清空硬盘|清空"},
		{"Keep system", "Keep the system on %s", "keep the system there", "保存系统设置到|保存系统设置"},
	} {
		zh, verb, _ := cut(o[3], "|")
		m[o[0]], m[o[1]], m[o[2]] = zh, zh+" %s", verb
	}
	Add(m)
}

func cut(s, sep string) (string, string, bool) {
	for i := 0; i+len(sep) <= len(s); i++ {
		if s[i:i+len(sep)] == sep {
			return s[:i], s[i+len(sep):], true
		}
	}
	return s, "", false
}
