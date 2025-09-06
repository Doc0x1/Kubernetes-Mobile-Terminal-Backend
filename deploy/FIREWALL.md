# HackTerm Firewall Configuration

The HackTerm backend automatically configures UFW (Uncomplicated Firewall) during VPS setup to secure your terminal application while allowing necessary traffic.

## Automatic UFW Setup

When `GO_ENV=production` and `HACKTERM_AUTO_SETUP=true`, the backend will:

1. **Install UFW** if not present
2. **Reset to defaults** (clean slate)
3. **Set secure policies**: Deny incoming, allow outgoing
4. **Configure essential rules**:

### Allowed Ports

| Port | Protocol | Purpose | Required |
|------|----------|---------|----------|
| 22 | TCP | SSH access | ✅ Critical |
| 10128 | TCP | HackTerm backend API/WebSocket | ✅ Required |
| 6443 | TCP | Kubernetes API server | ✅ Required |
| 10250 | TCP | Kubernetes kubelet API | ✅ Required |
| 10251-10252 | TCP | K8s scheduler/controller | ✅ Required |
| 2379-2380 | TCP | etcd database | ✅ Required |
| 30000-32767 | TCP | Kubernetes NodePort range | ✅ Required |
| 2376 | TCP | Docker daemon (optional) | ⚠️ Optional |

### Network Interfaces

- **lo** (loopback) - Local service communication
- **docker0** - Docker container bridge
- **cni0** - Container Network Interface
- **flannel.1** - K3s networking overlay

### Security Features

- **Rate limiting** on port 10128 to prevent abuse
- **Default deny** for all unspecified incoming traffic
- **Allow outgoing** for updates and container pulls

## Manual Firewall Commands

If you need to manually configure UFW:

```bash
# Check current status
sudo ufw status verbose

# Allow HackTerm backend
sudo ufw allow 10128/tcp

# Allow Kubernetes API
sudo ufw allow 6443/tcp

# Enable rate limiting on HackTerm port
sudo ufw limit 10128/tcp

# Reset firewall (caution!)
sudo ufw --force reset
```

## Troubleshooting

### Can't connect to HackTerm backend

1. **Check UFW status**:
   ```bash
   sudo ufw status
   ```

2. **Verify port 10128 is allowed**:
   ```bash
   sudo ufw status | grep 10128
   ```

3. **Test port connectivity**:
   ```bash
   # From another machine
   telnet your-vps-ip 10128
   ```

### Kubernetes pods can't communicate

1. **Check container interfaces**:
   ```bash
   sudo ufw status | grep -E "(docker0|cni0|flannel)"
   ```

2. **Verify K8s ports**:
   ```bash
   sudo ufw status | grep -E "(6443|10250|2379)"
   ```

### Locked out after firewall changes

1. **Console access** via VPS provider panel
2. **Disable UFW temporarily**:
   ```bash
   sudo ufw disable
   ```
3. **Re-run HackTerm setup** to restore proper rules

## Custom Configuration

To customize firewall rules, set environment variables before starting:

```bash
# Disable auto-firewall setup
export HACKTERM_AUTO_SETUP=false

# Configure manually
sudo ufw allow from trusted-ip to any port 6443
sudo ufw allow 10128/tcp
```

## Security Best Practices

1. **Never disable SSH** rule (port 22)
2. **Use fail2ban** for SSH brute-force protection
3. **Regularly review** UFW logs: `sudo tail -f /var/log/ufw.log`
4. **Monitor connections**: `sudo netstat -tulpn | grep :10128`
5. **Keep firewall rules minimal** - only allow what's needed

## Emergency Access

If locked out:
1. Use VPS provider console/VNC access
2. Disable UFW: `sudo ufw disable`
3. Fix SSH configuration
4. Re-enable with: `sudo systemctl restart hackterm`

The HackTerm backend will automatically reconfigure UFW on next startup.