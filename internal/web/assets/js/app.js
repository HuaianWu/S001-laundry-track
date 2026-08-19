// internal/web/assets/js/app.js
(function() {
  'use strict';

  // Confirm dialog for destructive actions
  function confirmAction(message) {
    return window.confirm(message);
  }

  // Add item row functionality for order creation
  function initOrderForm() {
    const container = document.getElementById('items-container');
    if (!container) return;

    const template = document.getElementById('item-template');
    if (!template) return;

    let itemIndex = 1;

    // Initialize existing rows
    container.querySelectorAll('.item-row').forEach(row => {
      const inputs = row.querySelectorAll('[name]');
      inputs.forEach(input => {
        const name = input.name;
        const match = name.match(/item_(\d+)_/);
        if (match) {
          const idx = parseInt(match[1], 10);
          if (idx > itemIndex) itemIndex = idx;
        }
      });
    });

    // Add new item row
    window.addItemRow = function() {
      itemIndex++;
      const clone = template.content.cloneNode(true);
      
      // Update names in the cloned template
      clone.querySelectorAll('[name]').forEach(el => {
        el.name = el.name.replace(/item_1_/, 'item_' + itemIndex + '_');
      });
      
      container.appendChild(clone);
      calculatePrice();
    };

    // Calculate price
    window.calculatePrice = function() {
      const categories = window.__categories || [];
      const fabrics = window.__fabrics || [];
      const addons = window.__addons || [];

      let subtotal = 0;
      
      for (let i = 1; i <= itemIndex; i++) {
        const catSelect = document.querySelector(`[name="item_${i}_category_id"]`);
        const fabSelect = document.querySelector(`[name="item_${i}_fabric_id"]`);
        if (!catSelect || !fabSelect) continue;

        const catId = parseInt(catSelect.value, 10);
        const fabId = parseInt(fabSelect.value, 10);
        if (!catId || !fabId) continue;

        const cat = categories.find(c => c.ID === catId);
        const fab = fabrics.find(f => f.ID === fabId);
        if (!cat || !fab) continue;

        let price = cat.BasePriceCents * fab.Coeff;
        const urgent = document.querySelector('[name="urgent"]');
        if (urgent && urgent.checked) {
          price *= 1.5;
        }
        price = Math.round(price);

        // Add addons
        const addonCheckboxes = document.querySelectorAll(`[name^="item_${i}_addon_"]`);
        addonCheckboxes.forEach(cb => {
          if (cb.checked) {
            const addonId = parseInt(cb.value, 10);
            const addon = addons.find(a => a.ID === addonId);
            if (addon) {
              price += addon.PriceCents;
            }
          }
        });

        subtotal += price;
      }

      // Apply discount
      const kindSelect = document.querySelector('[name="discount_kind"]');
      const valueInput = document.querySelector('[name="discount_value"]');
      let discount = 0;
      
      if (kindSelect && valueInput) {
        const kind = kindSelect.value;
        const value = parseInt(valueInput.value, 10) || 0;
        
        if (kind === 'percent') {
          discount = Math.round(subtotal * value / 10000);
        } else if (kind === 'amount') {
          discount = Math.min(value, subtotal);
        }
      }

      const total = subtotal - discount;

      const subtotalEl = document.getElementById('subtotal');
      const discountEl = document.getElementById('discount');
      const totalEl = document.getElementById('total');

      if (subtotalEl) subtotalEl.textContent = '¥' + (subtotal / 100).toFixed(2);
      if (discountEl) discountEl.textContent = '-¥' + (discount / 100).toFixed(2);
      if (totalEl) totalEl.textContent = '¥' + (total / 100).toFixed(2);
    };

    // Listen for changes
    document.addEventListener('change', window.calculatePrice);
    document.addEventListener('input', window.calculatePrice);

    // Initial calculation
    window.calculatePrice();
  }

  // Initialize on DOM ready
  document.addEventListener('DOMContentLoaded', function() {
    initOrderForm();
  });

  // Expose for inline handlers
  window.confirmAction = confirmAction;
})();
