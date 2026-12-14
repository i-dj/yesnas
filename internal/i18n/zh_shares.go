package i18n

// Chinese for shares.
func init() {
	Add(map[string]string{
		"My Files": "我的文件",
		"The user name %s can't be used to access shares":                                                  "用户名 %s 不能用来访问共享",
		"Share names can only contain letters, numbers, spaces, and _ . -":                                 "共享名称只能包含文字、数字、空格和 _ . -",
		"A share named %s already exists":                                                                  "已经有名为 %s 的共享",
		"Enter the addresses allowed to access over NFS":                                                   "请填写允许用 NFS 访问的地址",
		"Invalid address: %s":                                                                              "地址 %s 不对",
		"The share includes users that don't exist":                                                        "共享里有不存在的用户",
		"The folder name %s can't be used for a share":                                                     "文件夹名称 %s 不能用来共享",
		"Samba isn't installed. Run the helper install command again.":                                     "没有安装 Samba，请重新运行组件安装命令",
		"/%s holds the system's own files and can't be shared":                                             "/%s 存放的是系统自己的文件，不能共享",
		"/%s holds YesNAS's own files and can't be shared":                                                 "/%s 存放着 YesNAS 自己的文件，不能共享",
		"%s leads to %s, which can't be shared":                                                            "%s 实际指向 %s，不能共享",
		"The folder %s belongs to the system and can't be shared. Choose a folder that belongs to a user.": "文件夹 %s 属于系统，不能共享，请选择属于某个用户的文件夹",
		"Only administrators can share folders outside the storage pools":                                  "只有管理员才能共享存储池以外的文件夹",
		"The address range %s is too wide for NFS. Enter single addresses, or a range no wider than /16 for IPv4 or /48 for IPv6.": "地址范围 %s 太大，不能用于 NFS。请填写单个地址，或不大于 /16（IPv4）、/48（IPv6）的范围",
		"The folder %s doesn't exist": "文件夹 %s 不存在",
		"The pool isn't mounted":      "存储池没有挂载",
		"The folder %s belongs to another program and can't be shared. Choose another or create a new one.": "文件夹 %s 属于其他程序，不能共享，请换一个或新建",
		"Incorrect user or password":                                 "用户或密码不对",
		"Couldn't set the share password":                            "设置共享密码失败",
		"Unknown service":                                            "没有这个服务",
		"%s is a name the system already uses. Choose another name.": "「%s」是系统已经在用的名字，请换个名字",
		"Couldn't set the sign-in password":                          "设置登录密码失败",
		"Couldn't get SMB connections":                               "查不到 SMB 的连接",
		"Couldn't get SMB traffic":                                   "查不到 SMB 的流量",
		"The system doesn't have pam_namespace, so the folders visible over SSH can't be limited": "系统没有 pam_namespace，没法限制 SSH 能看到的文件夹",
		"Storage usage analysis hasn't finished":                                                  "空间统计没有完成",
		"Can't read the usage history":                                                            "读不到用量记录",
	})
}
