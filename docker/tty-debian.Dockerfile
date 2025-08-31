FROM debian:stable-slim

RUN apt-get update && \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      bash \
      zsh \
      sudo \
      tzdata \
      ca-certificates \
      locales \
      procps \
      less \
      vim-tiny \
      curl \
      git \
      grep \
      sed \
      coreutils \
      util-linux \
    && rm -rf /var/lib/apt/lists/* && update-ca-certificates

# Locales
RUN sed -i 's/# en_US.UTF-8 UTF-8/en_US.UTF-8 UTF-8/g' /etc/locale.gen && \
    locale-gen && update-locale LANG=en_US.UTF-8
ENV LANG=en_US.UTF-8

# Non-root user
ARG USERNAME=user
ARG UID=1000
ARG GID=1000
RUN groupadd -g $GID $USERNAME && \
    useradd -m -u $UID -g $GID -s /bin/bash $USERNAME && \
    usermod -aG sudo $USERNAME && \
    echo "$USERNAME ALL=(ALL) NOPASSWD:ALL" > /etc/sudoers.d/$USERNAME && \
    chmod 0440 /etc/sudoers.d/$USERNAME

USER $USERNAME
WORKDIR /home/$USERNAME

# Set up default dotfiles for bash and zsh
RUN echo '# Default bashrc for HackTerm' > /home/$USERNAME/.bashrc && \
    echo 'export TERM=xterm-256color' >> /home/$USERNAME/.bashrc && \
    echo 'export LANG=en_US.UTF-8' >> /home/$USERNAME/.bashrc && \
    echo 'export PS1="\[\033[01;32m\]\u@\h\[\033[00m\]:\[\033[01;34m\]\w\[\033[00m\]\$ "' >> /home/$USERNAME/.bashrc && \
    echo 'alias ll="ls -alF"' >> /home/$USERNAME/.bashrc && \
    echo 'alias la="ls -A"' >> /home/$USERNAME/.bashrc && \
    echo 'alias l="ls -CF"' >> /home/$USERNAME/.bashrc && \
    echo 'alias grep="grep --color=auto"' >> /home/$USERNAME/.bashrc && \
    echo 'alias fgrep="fgrep --color=auto"' >> /home/$USERNAME/.bashrc && \
    echo 'alias egrep="egrep --color=auto"' >> /home/$USERNAME/.bashrc && \
    echo '# Enable bash completion in interactive shells' >> /home/$USERNAME/.bashrc && \
    echo 'if ! shopt -oq posix; then' >> /home/$USERNAME/.bashrc && \
    echo '  if [ -f /usr/share/bash-completion/bash_completion ]; then' >> /home/$USERNAME/.bashrc && \
    echo '    . /usr/share/bash-completion/bash_completion' >> /home/$USERNAME/.bashrc && \
    echo '  elif [ -f /etc/bash_completion ]; then' >> /home/$USERNAME/.bashrc && \
    echo '    . /etc/bash_completion' >> /home/$USERNAME/.bashrc && \
    echo '  fi' >> /home/$USERNAME/.bashrc && \
    echo 'fi' >> /home/$USERNAME/.bashrc

# Set up zsh configuration
RUN echo '# Default zshrc for HackTerm' > /home/$USERNAME/.zshrc && \
    echo 'export TERM=xterm-256color' >> /home/$USERNAME/.zshrc && \
    echo 'export LANG=en_US.UTF-8' >> /home/$USERNAME/.zshrc && \
    echo 'PROMPT="%F{green}%n@%m%f:%F{blue}%~%f%# "' >> /home/$USERNAME/.zshrc && \
    echo 'alias ll="ls -alF"' >> /home/$USERNAME/.zshrc && \
    echo 'alias la="ls -A"' >> /home/$USERNAME/.zshrc && \
    echo 'alias l="ls -CF"' >> /home/$USERNAME/.zshrc && \
    echo 'alias grep="grep --color=auto"' >> /home/$USERNAME/.zshrc && \
    echo '# Enable command history' >> /home/$USERNAME/.zshrc && \
    echo 'HISTFILE=~/.zsh_history' >> /home/$USERNAME/.zshrc && \
    echo 'HISTSIZE=1000' >> /home/$USERNAME/.zshrc && \
    echo 'SAVEHIST=1000' >> /home/$USERNAME/.zshrc && \
    echo 'setopt SHARE_HISTORY' >> /home/$USERNAME/.zshrc && \
    echo 'setopt HIST_IGNORE_DUPS' >> /home/$USERNAME/.zshrc && \
    echo '# Enable auto-completion' >> /home/$USERNAME/.zshrc && \
    echo 'autoload -Uz compinit && compinit' >> /home/$USERNAME/.zshrc

# Create profile file for login shells
RUN echo '# Default profile for HackTerm' > /home/$USERNAME/.profile && \
    echo 'export PATH="/usr/local/bin:/usr/bin:/bin:/usr/local/sbin:/usr/sbin:/sbin"' >> /home/$USERNAME/.profile && \
    echo 'export EDITOR=vim' >> /home/$USERNAME/.profile && \
    echo 'export PAGER=less' >> /home/$USERNAME/.profile && \
    echo '# Source bashrc if running bash' >> /home/$USERNAME/.profile && \
    echo 'if [ "$BASH_VERSION" ]; then' >> /home/$USERNAME/.profile && \
    echo '    if [ -f "$HOME/.bashrc" ]; then' >> /home/$USERNAME/.profile && \
    echo '        . "$HOME/.bashrc"' >> /home/$USERNAME/.profile && \
    echo '    fi' >> /home/$USERNAME/.profile && \
    echo 'fi' >> /home/$USERNAME/.profile

# Set proper ownership for dotfiles
RUN chown -R $USERNAME:$USERNAME /home/$USERNAME/

ENV SHELL=/bin/bash

ENTRYPOINT ["sleep", "infinity"]
