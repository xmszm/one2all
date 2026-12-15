// one2all 是装在电脑上的「针」：内置 SSH 服务（终端、exec、sftp），
// 会话在断开后继续运行，并提供探针数据给手机端的针列表。
package main

import (
	"fmt"
	"os"

	"one2all/core/online"
	"one2all/core/version"
)

const usage = `one2all — 电脑上的针

用法:
  one2all version                             显示版本
  one2all update [--check|--accelerated]      直接更新（含预览版）；--check 只检查；--accelerated 第三方加速
  one2all node [-listen :2222] [-shell 路径]   运行针（SSH 服务 + 探针 + 会话保持）
  one2all <6 位短码>                          直接配对，核对手机指纹后确认一次
  one2all pair                                可选：交互输入自己手机的短码，授权并登录自启
  one2all pair <邀请>                         也兼容旧版长邀请
  one2all signal status|off                   查看或撤销跨网授权
  one2all signal use <default|https://域名>            更换 v3 信令，不变更授权
  one2all join <邀请>                          前台 P2P 直连，不中继；Ctrl+C 停止共享
  one2all link <令牌>                          执行手机「添加电脑」里复制的命令就连上（针没运行会在后台启动）
  one2all start [-listen :2222]                在后台运行针，并设为登录后自动启动
  one2all stop                                 停掉后台的针
  one2all autostart on|off                     开关登录后自动启动
  one2all key add <公钥文件|公钥内容>         允许一个客户端公钥连接
  one2all key list                             列出已允许的公钥
  one2all status                               打印本机探针数据
  one2all info                                 打印配置目录、主机指纹和默认 shell

连上针以后（ssh -p 2222 <电脑IP>）可用的命令:
  ssh -t ... one2all attach <名字>   进入或新建一个保持运行的会话（直接 ssh 进来就是 main）
  ssh ... one2all sessions           列出会话
  ssh ... one2all kill <名字>        结束一个会话
  ssh ... one2all status             探针数据（JSON）
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "version", "--version", "-v":
		fmt.Println("one2all", version.Tag)
	case "update":
		err = runUpdate(os.Args[2:])
	case "node":
		err = runNode(os.Args[2:])
	case "pair":
		err = runSignalPair(os.Args[2:])
	case "signal":
		err = runSignal(os.Args[2:])
	case "join":
		err = runJoin(os.Args[2:])
	case "link":
		err = runLink(os.Args[2:])
	case "daemon": // 内部用：后台看门狗，由 start/link 启动
		err = runDaemon(os.Args[2:])
	case "start":
		err = runStart(os.Args[2:])
	case "stop":
		err = runStop(os.Args[2:])
	case "autostart":
		err = runAutostart(os.Args[2:])
	case "key":
		err = runKey(os.Args[2:])
	case "status":
		err = printStatus()
	case "info":
		err = printInfo()
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		if _, e := online.ParseShort(os.Args[1]); len(os.Args) == 2 && e == nil {
			err = runSignalPair(os.Args[1:])
			break
		}
		fmt.Print(usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "one2all:", err)
		os.Exit(1)
	}
}
