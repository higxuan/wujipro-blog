---
title: "Git Clone SSH 权限被拒的解决方法"
date: 2026-04-16T21:00:00+08:00
draft: false
tags: [git, ssh, troubleshooting]
categories: [开发工具]
summary: "使用 git clone 拉取 GitHub 仓库时遇到 SSH 权限被拒，快速切换 HTTPS 方式解决。"
---

## 问题描述

拉取 GitHub 仓库时，SSH 方式报错：

```bash
git clone git@github.com:user/repo.git
# git@github.com: Permission denied (publickey).
# fatal: Could not read from remote repository.
```

## 原因分析

本地没有配置 GitHub SSH Key，或者 SSH Agent 未加载对应密钥。

## 解决方案

### 方法一：使用 HTTPS（最快）

```bash
git clone https://github.com/user/repo.git
```

### 方法二：配置 SSH Key（推荐长期使用）

```bash
# 1. 生成密钥
ssh-keygen -t ed25519 -C "your_email@example.com"

# 2. 复制公钥到 GitHub Settings > SSH Keys
cat ~/.ssh/id_ed25519.pub

# 3. 测试连接
ssh -T git@github.com
```

## 总结

临时拉代码用 HTTPS 最快，长期开发建议配置 SSH Key，免去每次输密码的麻烦。
