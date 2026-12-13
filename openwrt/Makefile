include $(TOPDIR)/rules.mk

PKG_NAME:=farlink-router
PKG_VERSION:=1.0.0
PKG_RELEASE:=1
PKG_BUILD_DIR:=$(BUILD_DIR)/$(PKG_NAME)-$(PKG_VERSION)
PKG_BUILD_DEPENDS:=golang/host
GO_PKG:=github.com/key-zhzr/farlink-openwrt
GO_PKG_BUILD_PKG:=$(GO_PKG)
GO_PKG_LDFLAGS:=-s -w -X main.version=$(PKG_VERSION)
GO_PKG_INSTALL_EXTRA:=status.html
PKG_ASLR_PIE:=0

include $(INCLUDE_DIR)/package.mk
include $(TOPDIR)/feeds/packages/lang/golang/golang-package.mk

# The SDK defaults to cgo and external linking. The router has no libc dependency.
GO_PKG_BUILD_VARS+=CGO_ENABLED=0
GO_PKG_DEFAULT_LDFLAGS:=-linkmode internal

define Package/farlink-router
  SECTION:=net
  CATEGORY:=Network
  TITLE:=Farlink Wake-on-LAN agent
  URL:=https://github.com/key-zhzr/farlink-openwrt
  DEPENDS:=$(GO_ARCH_DEPENDS) +ca-bundle
endef

define Package/farlink-router/conffiles
/etc/config/farlink-router
/etc/farlink-router/binding.json
endef

# Link this directory into the SDK, keeping the module in its parent directory.
SOURCE_DIR:=$(abspath $(realpath $(CURDIR))/..)
define Build/Prepare
	$(INSTALL_DIR) $(PKG_BUILD_DIR)
	$(CP) $(SOURCE_DIR)/*.go $(SOURCE_DIR)/go.mod $(SOURCE_DIR)/go.sum $(SOURCE_DIR)/status.html $(PKG_BUILD_DIR)/
endef

define Package/farlink-router/install
	$(INSTALL_DIR) $(1)/usr/sbin $(1)/etc/init.d $(1)/etc/config
	$(INSTALL_BIN) $(GO_PKG_BUILD_BIN_DIR)/farlink-openwrt $(1)/usr/sbin/farlink-router
	$(INSTALL_BIN) ./files/farlink-router.init $(1)/etc/init.d/farlink-router
	$(INSTALL_CONF) ./files/farlink-router.config $(1)/etc/config/farlink-router
endef

$(eval $(call GoBinPackage,farlink-router))
$(eval $(call BuildPackage,farlink-router))
