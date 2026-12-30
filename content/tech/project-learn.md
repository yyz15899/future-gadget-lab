+++
cover = '/images/uploads/6mmig6feb6rkkpgpe5cxyhky4p.webp'
date = '2026-12-28T14:16:56Z'
description = '主要用于复盘遇到的一些问题'
draft = false
tags = ['GO', 'Learn']
title = '开发经验'
+++
## Hugo 静态页面构建
设置90s超时 传入执行Build构建 这里会用到 exec.CommandContext()在终端输入特定指令
但在Cmd.CombinedOutput()才会真正执行这个指令

