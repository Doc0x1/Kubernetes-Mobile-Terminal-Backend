# syntax=docker/dockerfile:1.7
FROM alpine:latest

# Install shells & common utilities
RUN apk add --no-cache \
      bash \
      zsh \
      shadow \
      sudo \
      tzdata \
      ca-certificates \
      coreutils \
      util-linux \
      grep \
      sed \
      less \
      vim \
      curl \
      git \
      procps \
  && update-ca-certificates

# Non-root user (uid/gid 1000)
ARG USERNAME=user
ARG UID=1000
ARG GID=1000
RUN groupadd -g $GID $USERNAME && \
    useradd -m -u $UID -g $GID -s /bin/bash $USERNAME && \
    echo "$USERNAME ALL=(ALL) NOPASSWD:ALL" > /etc/sudoers.d/$USERNAME && \
    chmod 0440 /etc/sudoers.d/$USERNAME

# Setup user environment and dotfiles
USER $USERNAME
WORKDIR /home/$USERNAME

# Set up default dotfiles for bash and zsh
RUN echo '# Default bashrc for HackTerm Alpine' > /home/$USERNAME/.bashrc && \
    echo 'export TERM=xterm-256color' >> /home/$USERNAME/.bashrc && \
    echo 'export LANG=C.UTF-8' >> /home/$USERNAME/.bashrc && \
    echo 'export PS1="\[\033[01;32m\]\u@\h\[\033[00m\]:\[\033[01;34m\]\w\[\033[00m\]\$ "' >> /home/$USERNAME/.bashrc && \
    echo 'alias ll="ls -alF"' >> /home/$USERNAME/.bashrc && \
    echo 'alias la="ls -A"' >> /home/$USERNAME/.bashrc && \
    echo 'alias l="ls -CF"' >> /home/$USERNAME/.bashrc && \
    echo 'alias grep="grep --color=auto"' >> /home/$USERNAME/.bashrc && \
    echo 'alias apk-search="apk search"' >> /home/$USERNAME/.bashrc && \
    echo 'alias apk-info="apk info"' >> /home/$USERNAME/.bashrc

# Set up zsh configuration
RUN echo '# Default zshrc for HackTerm Alpine' > /home/$USERNAME/.zshrc && \
    echo 'export TERM=xterm-256color' >> /home/$USERNAME/.zshrc && \
    echo 'export LANG=C.UTF-8' >> /home/$USERNAME/.zshrc && \
    echo 'PROMPT="%F{green}%n@%m%f:%F{blue}%~%f%# "' >> /home/$USERNAME/.zshrc && \
    echo 'alias ll="ls -alF"' >> /home/$USERNAME/.zshrc && \
    echo 'alias la="ls -A"' >> /home/$USERNAME/.zshrc && \
    echo 'alias l="ls -CF"' >> /home/$USERNAME/.zshrc && \
    echo 'alias grep="grep --color=auto"' >> /home/$USERNAME/.zshrc && \
    echo 'alias apk-search="apk search"' >> /home/$USERNAME/.zshrc && \
    echo 'alias apk-info="apk info"' >> /home/$USERNAME/.zshrc && \
    echo '# Enable command history' >> /home/$USERNAME/.zshrc && \
    echo 'HISTFILE=~/.zsh_history' >> /home/$USERNAME/.zshrc && \
    echo 'HISTSIZE=1000' >> /home/$USERNAME/.zshrc && \
    echo 'SAVEHIST=1000' >> /home/$USERNAME/.zshrc && \
    echo 'setopt SHARE_HISTORY' >> /home/$USERNAME/.zshrc && \
    echo 'setopt HIST_IGNORE_DUPS' >> /home/$USERNAME/.zshrc && \
    echo '# Enable auto-completion' >> /home/$USERNAME/.zshrc && \
    echo 'autoload -Uz compinit && compinit' >> /home/$USERNAME/.zshrc

# Create profile file for login shells
RUN echo '# Default profile for HackTerm Alpine' > /home/$USERNAME/.profile && \
    echo 'export PATH="/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"' >> /home/$USERNAME/.profile && \
    echo 'export EDITOR=vim' >> /home/$USERNAME/.profile && \
    echo 'export PAGER=less' >> /home/$USERNAME/.profile && \
    echo '# Source bashrc if running bash' >> /home/$USERNAME/.profile && \
    echo 'if [ "$BASH_VERSION" ]; then' >> /home/$USERNAME/.profile && \
    echo '    if [ -f "$HOME/.bashrc" ]; then' >> /home/$USERNAME/.profile && \
    echo '        . "$HOME/.bashrc"' >> /home/$USERNAME/.profile && \
    echo '    fi' >> /home/$USERNAME/.profile && \
    echo 'fi' >> /home/$USERNAME/.profile

# Set proper ownership for dotfiles (Alpine doesn't need this as we're already user)
# but add for consistency
RUN chown -R $USERNAME:$USERNAME /home/$USERNAME/ 2>/dev/null || true

# Default to bash
ENV SHELL=/bin/bash

# Keep alive for exec sessions
ENTRYPOINT ["sleep", "infinity"]
