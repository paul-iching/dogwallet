# 安全与密码学规范 (Security Specification)

采用 PBKDF2-HMAC-SHA512（100,000 次迭代）+ AES-256-GCM 独立盐值加密存储助记词与多链私钥，支持临时文件写入 + fsync + 原子重命名及 5 次错误密码锁定 60 秒限流器。
